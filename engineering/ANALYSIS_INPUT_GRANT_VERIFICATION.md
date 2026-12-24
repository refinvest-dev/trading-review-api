# 분석 입력 grant(U2) 격리 구현 검증

[D9의 구현 후속 단위](../docs/design/analysis-worker/preparation-deadline-and-leases.md#구현-후속-단위) 중 U2다(2026-12-24).
[U1](ANALYSIS_INPUT_STORE_VERIFICATION.md)이 Run에 묶은 두 파일을 Compute가 한 번씩 읽어 가는 grant의 발급과 교환이며,
결정은 [D8-5](../docs/design/analysis-worker/input-artifact-storage.md#d8-5-grant-발급교환갱신)를 따른다.

API process에는 분석 전용 설정 `analysisInputGrantsEnabled`를 켤 때만 route가 생긴다. 기본은 꺼짐이고 이 설정만으로는
API가 시작되지 않는다. **grant를 발급하는 소비자는 없다**(create 제출은 U3, Worker 조립은 U5).
`migrations/analysis/0008`은 테스트 schema에만 적용했고 기존 DB에는 적용·baseline·repair하지 않았다.
**U3의 발급 조건과 U4(삭제 연동) 전에는 활성화하지 않는다.**
(2026-12-24: 두 가지 모두 격리 구현했다. 삭제 연동은 [U4 기록](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)에 있다.)

## 구현

| 위치 | 내용 |
|---|---|
| [`contract/inputgrant`](../internal/modules/analysis/contract/inputgrant/inputgrant.go) | `Issue`(두 role의 grant 한 쌍)·`Redeem`, 오류, route path |
| [`preparation.NewGrants`](../internal/modules/analysis/preparation/grant.go) | 기존 기능 package 안의 조립. ADR-0008 적용 범위는 바뀌지 않는다 |
| [발급](../internal/modules/analysis/preparation/internal/application/issue_grant.go)·[교환](../internal/modules/analysis/preparation/internal/application/redeem_grant.go)·[공통 검사](../internal/modules/analysis/preparation/internal/application/grant.go) | 순서와 조건. 부모 잠금 뒤 Run을 읽는 순서는 [U1의 bind와 공유](../internal/modules/analysis/preparation/internal/application/run.go) |
| [HTTP](../internal/modules/analysis/preparation/internal/adapter/http/inputgrant/handler.go) | `GET /internal/trading-review/analysis-input-grants/{token}`. log를 남기지 않는다 |
| [읽기 전용 파일](../internal/modules/analysis/preparation/internal/adapter/filestore/reader.go) | 존재·size·magic 확인과 검증한 평문 읽기. 쓰지 않는다 |
| [PostgreSQL](../internal/modules/analysis/preparation/internal/adapter/postgres/grant.go)·[`0008`](../migrations/analysis/0008_input_grants.sql) | token hash만 저장. binding과 파일 행을 참조한다 |
| [`bootstrap`](../internal/bootstrap/analysis_input_grant.go) | 전용 설정 `analysisInputGrantSettings`(`root`·`keyFile`·`keyVersion`·`secretFile`·`baseURL`·`maxConcurrent`·`downloadTimeout`) |

## 규칙

- token은 정규화 grant와 같은 [`platform/granttoken`](../internal/platform/granttoken/token.go)이다. 저장은 SHA-256 hex뿐이다.
  HMAC key는 설정한 secret에서 분석 전용 문자열로 다시 파생하므로 **두 route에 같은 secret 파일을 써도** token이 통하지 않는다.
- 유효 시간은 DB 시각 기준 4분 30초다. 다시 발급해도 앞선 grant를 무효로 하지 않는다(같은 create를 다시 보낼 때 이미 보낸
  grant가 남아 있어야 한다).
- 발급: Tx에서 조건 확인 → Tx 밖에서 두 파일의 존재·size·magic 확인 → token 생성 → 한 Tx에서 조건을 다시 확인하고 두 행을
  함께 insert. 한쪽이 안 되면 둘 다 없다.
- 교환: 서명 확인 → 한 Tx에서 부모 잠금, Run 확인, 한 문장의 `UPDATE ... RETURNING` 소비 → commit 뒤 파일 읽기.
  거절은 모두 404이고 grant를 쓰지 않는다. 소비 뒤의 읽기 실패는 503이며 다시 쓸 수 없다.
- 조건: Run `PENDING`·`RUNNING`, Run이 고정한 Book·Session·ledger·manifest hash가 현재와 같음, binding과 파일 행의
  role·SHA, `deletionGeneration=0`([ADR-105 C1](../docs/design/analysis-worker/input-artifact-storage.md#context에서-먼저-정할-것)),
  Account·Book `ACTIVE`, Session `ACCEPTED`, 삭제 대기·tombstone 아님. Raw-only 삭제는 막지 않는다.
- 부모 상태는 Record의 [`LockSource`](../internal/modules/tradingrecord/contract/analysisadmission)로만 읽는다.
  Analysis SQL은 Record table을 읽지 않는다.
- 파일 하나를 통째로 메모리에 복호화해 응답한다. 동시 다운로드는 `maxConcurrent`(1~64)이며 평문은 `Close`에서 지운다.

## 설계와 다르게 한 것

- D8-5 표는 부모 공유 잠금과 "redemption은 부모 잠금을 잡지 않음"을 적었다. 구현은 발급과 교환 모두 `LockSource`
  (Account·Book `FOR UPDATE`, Session `FOR SHARE`)를 쓴다. 현재 상태를 읽는 Record의 공개 계약이 이것뿐이기 때문이다.
  삭제가 먼저 commit하면 거절하는 결과는 같고, 진행 중인 삭제 뒤에서 교환이 기다리며, 같은 Account·Book의 교환·발급·접수가
  서로 직렬화된다. 그 지연은 측정하지 않았다.

## U3에 남긴 조건

U1·접수 schema에 값이 없어 만들지 않았다. U3가 값을 만들면서 발급과 교환에 더해야 한다.
후속(2026-12-24): [U3](ANALYSIS_SUBMISSION_VERIFICATION.md)가 attempt token 대조와 send fence를 발급·교환에 더하고 create 제출에서
발급을 호출한다. 재시도 attempt의 파일 복구는 일부만 정했다. 아래는 U2 당시의 상태다.

- **현재 attempt token 대조.** grant 행은 발급 때의 `attemptToken`을 저장하지만 비교할 "현재 attempt"가 아직 없다.
  교환은 attempt token을 검사하지 않는다.
- **send fence.** D8-5의 발급 조건 "Dispatch가 보낸 의도를 가짐"이 없다. 지금 발급은 Dispatch를 보지 않는다.
- **갱신 때의 파일 유실.** 발급은 파일이 없거나 size·magic이 다르면 `ErrInputMissing`이다. U1의 `Prepare`는 `PENDING`만
  고치므로(`RUNNING`은 `OBSOLETE`) 재시도 attempt의 갱신에서 잃은 파일을 되살릴 경로가 없다. 기한 뒤에도 같다.
- 같은 size의 내용 손상은 발급을 통과하고 교환의 503으로 드러난다(D8의 발급 전 확인은 존재·size다).

## 결과

실행 환경: Windows 11, Go 1.27.4, 이 작업용으로 새로 만든 PostgreSQL 17.6 cluster의 loopback `refinvest_integration`.
`-race`와 Linux는 로컬에서 실행하지 않았다(PR의 CI가 실행한다). 수용 기준은
[D9의 초안](../docs/design/analysis-worker/preparation-deadline-and-leases.md#수용-기준-초안)이며 증거는
[통합 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_input_grant_test.go)다.

| ID | 판정 | 증거와 범위 |
|---|---|---|
| AIW-A09 | 통과 | 두 파일이 복호화한 byte로 한 번씩 응답하고 디스크는 암호문, DB는 token hash뿐이다. 같은 token의 동시 8건 중 200 1건·404 7건. 다시 발급해도 앞선 grant가 남는다 |
| AIW-A10 | **일부** | Run 실패·완료·고정 manifest hash, generation, role, grant·파일 행의 hash, 만료, Account·Book 비활성·삭제 대기·tombstone, Session 상태·삭제 대기·tombstone을 하나씩 바꾸면 404, 되돌리면 같은 grant가 200. **attempt token은 미실행**이다(비교할 값이 U3까지 없다). 부모 상태는 SQL로 바꿨다 |
| AIW-A11 | 통과 | Raw-only 삭제를 실제 접수한 뒤(접수까지이며 삭제 cycle은 돌리지 않았다) 이전·새 grant가 성공. Session·Book·Account 삭제의 실제 접수가 commit 중일 때 대기한 교환은 404·발급은 거절, 뒤에도 같고 grant는 소비되지 않는다 |
| AIW-A12 | 통과 | `bootstrap.Main`의 TLS에서 `Content-Type` 정확 일치, `Content-Encoding` 없음(`gzip`을 요청해도), `Content-Length`, `no-store`, redirect 없음. Compute main `f7f6332`의 `download_inputs`가 두 파일을 읽고 재사용을 `INPUT_REFERENCE_EXPIRED`(retryable)로 읽었다. **Compute 확인은 로컬 opt-in이며 CI에서는 실행하지 않는다** |
| AIW-A13 | 통과 | 한 process에 두 route를 켜고 secret 파일을 공유. 서로의 route에서 404이고 원래 route에서는 성공. `DEBUG` log에 token·URL·route path·root·secret·key 경로가 없다. 새 handler는 span을 만들지 않는다. 살아 있는 두 grant의 교차는 handler 단위로, 한 process의 교차는 살아 있는 분석 token과 정규화 path로 서명만 한 token으로 확인했다 |

추가로 잘못된 명령·binding 없는 Run·위조 token·query·추가 segment·다른 method가 행이나 소비 없이 거절되는 것, 파일 삭제·잘림·magic
변조의 `ErrInputMissing`과 U1 재준비 뒤 성공, 같은 size 손상의 503을 확인했다.
[설정 테스트](../internal/bootstrap/analysis_input_grant_test.go)는 기본 꺼짐과 닫힌 설정을 확인한다.

## 저장소 검사

| 검사 | 결과 |
|---|---|
| `gofmt`(변경 파일, LF 기준), `go build ./...`, `go vet ./...` | 통과 |
| `internal/architecture` | 통과. 새 기능 package가 없어 규칙 사례는 바꾸지 않았다 |
| `go test -p 1 ./...`(PostgreSQL 필수) | 첫 실행은 `bootstrap`·`accountcreate`·`accountlist`·`bookcreate`·`bookdeletion`·`importcreate`에서 실패했고 뒤의 두 package는 기본 package 제한 10분도 넘겼다. 6개 package를 `-timeout=40m`으로 다시 실행하고 실패한 테스트만 반복해, 아래 하나를 빼고 4회 안에 통과했다. 새 테스트는 어느 실행의 실패 목록에도 없다. 한 번에 전부 통과한 실행은 없다 |

실패 message는 [U1 기록](ANALYSIS_INPUT_STORE_VERIFICATION.md#저장소-검사)의 간헐적 Windows socket 오류(WSAEFAULT 10014)와 그 파생
형태였다. `TestImportSessionGETMainIndependentSelection`은 5회 연속 실패했고(이 5회는 `Main`의 log를 남기지 않아 원인을 직접 보지
못했다), 이어 log를 출력해 단독 실행한 16회 중 8회가 통과했으며 실패한 8회는 모두 listen 전 `listener` stage의 10014였다.

## 재현

```powershell
$env:TRADING_REVIEW_TEST_DATABASE_URL = "<loopback refinvest_integration>"
```

Compute 입력 읽기 함수까지 확인하려면 Compute checkout의 `src`를 지정한다(`python` 필요, 파일을 쓰지 않는다).

```powershell
$env:TRADING_REVIEW_TEST_COMPUTE_SRC = "<compute-api/refinvest/src>"
```

```powershell
go test -count=1 -run "AnalysisInputGrant|AnalysisAndNormalizationGrants" ./internal/modules/tradingrecord/tests/integration/importcreate/
```

## 남은 것과 한계

- U3: 위의 attempt token·send fence 조건과 발급 호출, 재시도 attempt의 파일 복구, grant 갱신.
- U4: grant → binding → Run 순서의 행 삭제. grant는 binding을 참조한다. 지금은 binding이 있는 Run의 삭제가 보류되므로
  기존 삭제 code에는 영향이 없다.
- 소비한 뒤 동시 다운로드 한도를 기다리다 시간이 끝나거나 응답이 끊기면 grant는 쓴 것으로 남는다(D8-5의 알려진 비용).
- 큰 파일의 시간·메모리, 동시 교환의 부하, 실제 Compute job 경유, 운영의 secret·TLS 신뢰·host 목록
  (Compute `REFINVEST_TRADING_REVIEW_ARTIFACT_HOSTS`에 Go API host 추가)·proxy의 access log는 확인하지 않았다.
