# 분석 입력 준비·저장·binding(U1) 격리 구현 검증

[D9의 구현 후속 단위](../docs/design/analysis-worker/preparation-deadline-and-leases.md#구현-후속-단위) 중 U1이다(2026-12-23).
접수한 `PENDING` Run의 입력 두 파일을 [F1](ANALYSIS_INPUT_VERIFICATION.md)로 만들고, 암호화해 Go 소유 root에 두고, Run에 한 번만 묶는다.
저장 규칙은 [D8](../docs/design/analysis-worker/input-artifact-storage.md), 실패 code와 보존 등급은 Context
[ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md)를 따른다.

**Main·HTTP·Worker·환경 설정에 연결하지 않았다.** grant, claim·lease, Compute 호출, Run 실패 저장, 삭제 연동은 없다.
`migrations/analysis/0007`은 테스트 schema에만 적용했고 기존 DB에는 적용·baseline·repair하지 않았다.
**U4(삭제 연동) 전에는 활성화하지 않는다.** 삭제가 아직 이 파일과 binding을 지우지 못한다.
(2026-12-24: [U4](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)가 삭제 연동을 격리 구현했다. 아래 AIW-A05의 남은 순서도 그 기록에서 확인했다.)

## 구현

| 위치 | 내용 |
|---|---|
| [`platform/granttoken`](../internal/platform/granttoken/token.go) | 정규화의 grant token 기법을 옮김. route path를 호출자가 주는 것 말고 동작은 같다. U2가 함께 쓴다 |
| [`contract/preparation`](../internal/modules/analysis/contract/preparation/preparation.go) | `Prepare`(`BOUND`·`FAILED`·`OBSOLETE`)와 `SweepTemporaries` |
| [`analysis/preparation`](../internal/modules/analysis/preparation/preparation.go) | 기능 package 조립([ADR-0008](../docs/adr/0008-feature-packages-within-a-module.md)) |
| [Application](../internal/modules/analysis/preparation/internal/application/prepare.go) | 순서, 자기 치유, 실패 mapping, 크기 한도 |
| [파일 저장소](../internal/modules/analysis/preparation/internal/adapter/filestore/store.go) | `{root}/{revisionId}/{role}-{sha256}.json`, 형식 `RIA3`, 파일별 DEK |
| [PostgreSQL](../internal/modules/analysis/preparation/internal/adapter/postgres/store.go)·[`0007`](../migrations/analysis/0007_input_artifacts.sql) | Revision 파일 행과 Run binding |
| [`contract/revisionfiles`](../internal/modules/tradingrecord/contract/revisionfiles/revisionfiles.go)·[workspace 구현](../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/revision_copies.go) | Revision 삭제가 쓰는 잠금·삭제 표식을 writer에게 빌려 줌 |
| [`bootstrap`](../internal/bootstrap/analysis_preparation.go) | 명시 값으로만 조립하며 Main은 부르지 않는다 |

## 규칙

- 순서는 **두 파일을 메모리에 생성 → 임시 이름으로 암호화 기록·fsync → 파일 행과 binding을 한 Tx에 commit → 최종 이름으로 rename**이다.
  파일의 DEK는 그 Tx의 행에만 있으므로 commit 전에 최종 이름을 주면 중단 뒤 열 수 없는 파일이 남는다. commit 뒤
  rename 전에 멈추면 binding은 있고 파일이 없으며, 다음 호출이 같은 key와 같은 byte로 다시 만든다.
- bind Tx는 Account → Book → Session을 잠근 뒤 Run을 `FOR UPDATE`로 읽고 `PENDING`·Dispatch `PENDING`을 다시 확인한다.
  기한은 생성 시작 전에만 본다.
- binding은 Run `version`을 1 올린다. [삭제의 Run 정리](ANALYSIS_RUN_DELETION_VERIFICATION.md)는 `version=0`만 지우므로
  binding이 있는 Run의 삭제는 `CANCELLING_JOBS`에 머문다. 삭제 code와 schema 의존은 바꾸지 않았다.
- 같은 Revision을 두 호출이 동시에 만들면 먼저 commit한 파일 행의 key가 남고, 진 쪽은 그 key로 다시 쓴다.
- role의 다른 hash 파일은 덮지 않는다(`INPUT_CONTENT_HASH_MISMATCH`). 파일 행과 다시 만든 byte의 size가 다르면
  `INPUT_CONTENT_LENGTH_MISMATCH`, SHA·media type이 다르면 `INPUT_CONTENT_HASH_MISMATCH`다.
- 감싼 DEK를 열 수 없으면 손상이 아니라 설정 장애로 보고 파일을 덮지 않는다.
- 한도는 파일마다의 평문 byte이며 기본 100 MiB, 설정 상한 512 MiB다. 준비 하나는 두 평문과 암호문 사본을 메모리에 둔다.
  동시 준비 수 기본은 1이다.
- `FAILED`는 반환만 한다. Run·Dispatch에 저장하는 것은 U3다.

## 결과

실행 환경: Windows 11, Go 1.27.4, 이 작업용으로 새로 만든 PostgreSQL 17.6 cluster의 loopback `refinvest_integration`.
`-race`와 Linux는 로컬에서 실행하지 않았다(PR의 CI가 실행한다). 수용 기준은
[D9의 초안](../docs/design/analysis-worker/preparation-deadline-and-leases.md#수용-기준-초안)이며 증거는
[통합 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_preparation_test.go)다.

| ID | 판정 | 증거와 범위 |
|---|---|---|
| AIW-A01 | 통과 | 같은 Run 재호출은 같은 결과를 주고 파일을 다시 쓰지 않는다. 빈 root에서 만든 같은 Revision의 파일은 평문·size·SHA가 같다. 디스크에는 한 쌍뿐이다 |
| AIW-A02 | 통과 | 별도 process를 첫 파일 뒤·두 파일 뒤·bind commit 뒤·첫 rename 뒤에서 종료. bind commit 요청 유실과 응답 유실 주입. binding은 전부 있거나 없고 다음 호출이 완료한다. 파일 한 개를 쓰는 **도중**의 종료는 주입하지 않았다(남는 것은 읽지 않는 임시 파일이다) |
| AIW-A03 | 통과 | 같은 Revision의 둘째 Run은 binding만 만든다. 두 instance가 동시에 만든 경우(같은 Run, 다른 Run)도 한 쌍이며 모두 열린다. 다른 hash의 파일은 남는다 |
| AIW-A04 | 통과 | 큰 파일보다 1 byte 작은 한도와 16 byte 한도에서 `ANALYTICS_INPUT_TOO_LARGE`, 파일 0. 정확히 같은 한도는 통과 |
| AIW-A05 | **일부** | 삭제 표식 뒤에는 쓰지 않고 `OBSOLETE`, 파일 0. 삭제 접수가 먼저 commit하면(Session·Book·Account, 대기 중인 bind 포함) binding·파일 0. **bind가 먼저 commit하면 binding과 파일이 남고** 삭제가 Run을 센 뒤 `CANCELLING_JOBS`에서 보류한다. 지우는 것은 U4다 |
| AIW-A06 | 통과 | 파일·디렉터리 삭제, 잘림, 늘어남, 같은 크기 변조, magic 변조를 같은 byte로 복구. 행의 size·SHA를 바꾸면 `INPUT_CONTENT_*`이며 파일을 쓰지 않는다 |
| AIW-A07 | 통과 | 테스트가 형식대로 따로 복호화해 SHA를 확인. 디스크에 평문 조각이 없고 경로는 Revision ID·role·SHA뿐이다. 행에는 60 byte의 감싼 key만 있다 |
| AIW-A08 | 통과 | export와 bind 사이의 삭제 접수 3종과 Session 삭제 대기는 `OBSOLETE`, binding 없음. 기한 뒤 `TEMPORARY_DEPENDENCY_FAILURE`(retryable), `INPUT_SCHEMA_UNSUPPORTED`·`EVIDENCE_REFERENCE_INVALID`·`INTERNAL_ERROR`는 D9-5와 같다. builder 오류는 주입했고 Run과 Revision의 hash 불일치는 저장 값을 바꿔 확인했다. 원본만 삭제는 Session generation 증가를 SQL로 흉내냈다 |

추가로 sweep이 쓰는 중인 Revision의 임시 파일을 남기고, 종료한 process의 임시 파일을 지우는 것을 확인했다.

## 저장소 검사

| 검사 | 결과 |
|---|---|
| `gofmt`(변경 파일, LF 기준), `go build ./...`, `go vet ./...` | 통과 |
| `internal/architecture` | 통과. `analysis/preparation`의 금지·허용 사례를 추가 |
| `go test -p 1 ./...`(PostgreSQL 필수) | 첫 실행은 `bootstrap`·`bookcreate`·`bookdeletion`·`importcreate`에서 실패가 있었다. 실패한 테스트만 다시 실행해 두 번 안에 모두 통과했다. 한 번에 전부 통과한 실행은 없다 |

실패는 이 Windows 환경의 간헐적 socket 오류다. listen과 PostgreSQL dial에서 `bind: ... invalid pointer address`
(WSAEFAULT 10014)가 났고, 오류를 숨기는 발행 fixture는 `Account/Book fixture setup failed`·
`integration DB identity verification failed`·`poll = false`로 드러난다. 뒤의 세 형태는 변경 전 `origin/main`(`aab961e`)의
사본에서 `TestAnalysisDeletionHoldsWhatItCannotProveGone`을 반복 실행할 때도 났다. 새 테스트도 같은 이유로 실행마다 다른
하나가 실패할 수 있었고, 각각 다시 실행해 통과했다. 중단 process 테스트는 5회 반복해 통과했다.

## 재현

```powershell
$env:TRADING_REVIEW_TEST_DATABASE_URL = "<loopback refinvest_integration>"
```

```powershell
go test -count=1 -run "AnalysisPreparation|ConcurrentAnalysisPreparations|AnalysisDeletionHoldsABoundRun" ./internal/modules/tradingrecord/tests/integration/importcreate/
```

## 남은 것과 한계

후속(2026-12-24): [U3](ANALYSIS_SUBMISSION_VERIFICATION.md)가 claim epoch·nonce 대조와 binding의 `claim_epoch`, 조회 목록의
`ANALYTICS_INPUT_TOO_LARGE`를 더했다. 아래의 해당 두 항목은 U1 당시의 상태다.

- 삭제(U4): binding 행 정리, Go root의 Revision 파일 정리, binding이 있는 Run의 삭제 완료. 지금은 Go root를 지우는 경로가 없다.
- D8-3 후보의 binding column 중 `bind한 claim epoch`는 없고 claim epoch·nonce 대조도 하지 않는다. claim을 만드는 U3가 더한다.
- `SweepTemporaries`를 주기적으로 부르는 것은 Worker(U5)다. ADR-105의 임시 파일 `PT24H` 상한은 그때까지 지켜지지 않는다. 주기 실행은 [U5](ANALYSIS_WORKER_VERIFICATION.md)가 연결했다.
- 실패 저장(U3) 전에 `ANALYTICS_INPUT_TOO_LARGE`를 [조회의 공개 code 목록](../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/failure_codes.go)에
  더해야 한다. 지금 목록에 없어 저장하면 조회가 실패한다. code 이름은 Context가 검토를 요청해 둔 상태다.
- key는 version 하나만 읽는다. key 교체, backup 제외 적용, 감싼 key 접근 제거는 다루지 않았다.
- 큰 Revision의 시간·메모리·disk는 측정하지 않았다(AIW-A28).
- Linux의 OFD 잠금·rename, `-race`는 CI 결과로만 확인한다. 운영 DB·role·공유 volume은 확인하지 않았다.
