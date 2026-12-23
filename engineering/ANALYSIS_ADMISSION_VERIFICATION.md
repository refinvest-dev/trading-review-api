# Analysis 접수와 Run 저장 격리 구현 검증

Context [ADR-102 접수 정책](https://github.com/refinvest-dev/context/blob/c8d2f32/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md) 가운데
접수(`runTradingAnalysis`)의 저장까지를 격리 구현했다(2026-12-23). **Main·HTTP·Worker에 연결하지 않았고 접수는 열려 있지
않다.** 상태·목록 조회, owner HTTP, Worker, Compute 호출, 결과 발행은 없다. 어떤 환경에도 migration을 적용하지 않았고 V2
선택과 배포 설정 값도 바꾸지 않았다.

## 설계

| 항목 | 내용 |
|---|---|
| 호출 | [`contract/admission`](../internal/modules/analysis/contract/admission/admission.go)의 `Admit(ctx, Command) (Run, error)` |
| Command | owner, 위임의 Member revision, Revision ID, `Idempotency-Key`, `analyticsVersionSet`(생략 가능), `analysisConfig`, `publishAsLatest`(생략은 true) |
| Result | 현재 Run(ID, Book, Revision, 상태·단계, 고정한 VersionSet·config·hash, quality, 시각, 실패). `retryOf`는 저장만 한다 |
| Domain | [`admission/internal/domain`](../internal/modules/analysis/admission/internal/domain/run.go) `Run`, `analysisLogicalKey` |
| Use Case | [`Admit`](../internal/modules/analysis/admission/internal/application/admit.go). 형식 확인과 ID 발급은 Tx 밖, 나머지는 Tx 하나 |
| Record contract | [`contract/analysisadmission`](../internal/modules/tradingrecord/contract/analysisadmission/source.go) `LockSource`. [PostgreSQL 구현](../internal/modules/tradingrecord/analysisadmission/internal/adapter/postgres/source.go) |
| 저장 | [`0003`](../migrations/analysis/0003_run_identities_book_deletion_inventory.sql) identity, [`0004`](../migrations/analysis/0004_run_admission.sql) Run·Dispatch·key. [Record 등록 Guard](../migrations/tradingrecord/0011_run_identity_guard.sql) |
| 조립 | [`bootstrap.NewAnalysisAdmission`](../internal/bootstrap/analysis_admission.go). Main은 부르지 않는다 |
| 설정 | [`LoadAnalysisAdmission`](../internal/platform/config/analysis.go). 값은 아래 |

`0003`과 `tradingrecord/0011`은 `engineering/sql/book-deletion-inventory/`의 후보를 내용 그대로 옮긴 것이다. `0003`에는
Run이 참조할 `UNIQUE (id, owner_member_id, trading_book_id)`만 더했다. 재처리 identity는 후보로 남는다.

### 접수 Tx

순서는 정책의 인증·권위 → owner·삭제 → key → 기존 Run → 신규 접수 조건이다.

1. Member 행을 공유 잠금으로 읽어 위임의 revision과 대조한다. 함수 이름 `lock_trading_analysis_admit_member`는 Import
   접수와 같은 형태의 **후보**이며 Auth가 정의하기 전에는 존재하지 않는다. 테스트가 함수를 만든다.
2. Account control → Account → Book(`FOR UPDATE`), Session(`FOR SHARE`)을 잠그고 `ACTIVE`, 삭제 대기, tombstone을 확인한
   뒤 Revision의 hash·quality·결과 version·보충 입력 수를 읽는다. 다른 writer와 같은 순서이며 **같은 Account의 접수는 직렬화된다.**
3. `(owner, key)` 행을 삽입하거나 잠근다. 결속된 key면 요청을 Run에 고정한 값과 비교해 반환하고 끝난다. 생략한 VersionSet과
   tzdb version은 고정 값으로 읽는다.
4. `FAILED`가 아닌 같은 logical key의 Run이 있으면 key를 결속한다. `publishAsLatest`가 다르면 rollback한다.
5. 없으면 승인 VersionSet, tzdb version, V2 보충 입력을 확인하고 identity → Run → Dispatch → key를 저장한다. 실패 Run이
   있으면 가장 늦은 것을 `retry_of_run_id`에 둔다.

`analytics_version_set`과 config는 JCS 문서를 `text`로 저장한다. logical key는 `FAILED`가 아닌 행에만 유일하다.

### 오류

`ErrInvalidArgument`, `ErrInvalidKey`, `ErrInvalidConfig`, `ErrVersionUnavailable`, `ErrInputUnavailable`, `ErrNotFound`,
`ErrDeleted`, `ErrPayloadConflict`, `ErrStateConflict`, `ErrConcurrent`(40001·40P01), `ErrAuthorityDenied`,
`ErrAuthorityUnavailable`, `ErrIntegrity`, `ErrUnavailable`, `ErrOutcomeUnknown`. HTTP 상태·코드 mapping은 HTTP 단위에서
정한다. commit 결과를 모르면 `ErrOutcomeUnknown`이며 같은 key와 입력으로 다시 부른다.

### 설정

| 환경 변수 | 뜻 |
|---|---|
| `TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE` | 승인한 `analyticsVersionSet` 하나(64 KiB 이하). 선언한 hash가 계산값과 다르면 조립을 거절한다 |
| `TRADING_REVIEW_ANALYSIS_TIMEZONE_DATABASE_VERSION` | 새 Run에 고정하고 명시 값과 비교하는 version |
| `TRADING_REVIEW_ANALYSIS_PREPARATION_TIMEOUT` | 접수부터 Compute job 확인까지의 기한. 생략하면 `1h` |

`implementationDigest`가 Compute 배포와 같은지는 운영이 맞춘다. Go는 대조하지 않는다.

## 수용 조건과 결과

격리 PostgreSQL 17.6(Windows, loopback `refinvest_integration`, 이 작업 전용 cluster)에서 Go가 직접 발행한 V2 Revision으로
확인했다.

| ID | 조건 | 결과 | 증거 |
|---|---|---|---|
| ANA-A01 | 고정 vector의 `analyticsVersionSetHash`·`analysisLogicalKey`를 다시 만든다 | 통과 | [domain test](../internal/modules/analysis/admission/internal/domain/run_test.go), [vector 사본](../internal/modules/analysis/admission/testdata/README.md) |
| ANA-A02 | 접수는 identity·Run·Dispatch·key를 한 Tx에 남기고 거절은 아무것도 남기지 않는다 | 통과 | [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_admission_test.go) |
| ANA-A03 | 같은 key·같은 요청은 원 Run(`FAILED` 포함), 다른 요청은 충돌 | 통과 | 같은 파일 |
| ANA-A04 | 새 key는 진행·완료 Run에 결속, 의도가 다르면 충돌, 실패 뒤에는 `retryOf`를 가진 새 Run | 통과 | 같은 파일. 완료·실패 상태는 Worker가 없어 SQL로 만들었다 |
| ANA-A05 | 승인 밖 VersionSet, 다른 tzdb·잘못된 config, V1·불완전 보충 입력을 거절하고 ReviewUnit 0개 V2는 접수 | 통과 | 같은 파일. 손상 상태는 trigger를 끄고 만들었다 |
| ANA-A06 | 부재·타인·다른 표기의 ID는 `ErrNotFound`, 비활성·삭제 대기·tombstone은 `ErrDeleted`, 원본만 삭제는 허용 | 통과 | 같은 파일 |
| ANA-A07 | 같은 입력의 동시 접수(다른 key 3개, 같은 key 3개)는 Run 하나 | 통과 | 같은 파일. Account control 잠금 뒤에 모두 줄 세운 다음 풀었다 |
| ANA-A08 | commit 미전송·응답 유실에서 `ErrOutcomeUnknown`, 같은 key 재호출로 Run 하나 | 통과 | 같은 파일, wire fault injection |
| ANA-A09 | Book·Account·Session 삭제와의 두 commit 순서와 잠금 대기 | 통과 | [삭제 경합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_admission_deletion_test.go), production 삭제 접수 조립 |

ANA-A09의 삭제별 결과:

| 삭제 | 접수가 먼저 | 삭제가 먼저 |
|---|---|---|
| Book·Account | 삭제가 Run을 1개로 센다. 이후 접수는 `ErrDeleted` | 접수가 `ErrDeleted`, 행 없음 |
| Session | 삭제가 `ErrUnavailable`로 거절되고 요청을 남기지 않는다(fail closed) | 접수가 `ErrDeleted`, 행 없음 |

### 검사

Go 1.27.4 windows/amd64, main `c8ae185`(#293) 위에서 2026-12-23에 실행했다.

| 검사 | 결과 |
|---|---|
| `gofmt`(LF 정규화), `go build ./...`, `go vet ./...`, 문서 링크(`--changed`) | 통과 |
| `go mod tidy -diff` | 줄끝(CRLF) 차이만 있음. `go.mod`·`go.sum`은 바꾸지 않음 |
| `internal/architecture`, `internal/modules/analysis/...` | 통과 |
| 이 단위의 통합 test(`-run Analysis`) | 3회 중 2회 전부 통과. 1회는 하위 test 하나가 DB 연결 확인에서 실패 |
| `go test -p 1 -count=1 ./...`(격리 DB 필수, main `45f8b54` 기준) | **실패 있음.** 57개 package 통과, `bookdeletion`·`importcreate`·`httpserver`에서 일부 test 실패 |
| `platform/...`, `bootstrap`, `analysis/...`, `importcreate`, `bookdeletion`, `bookcreate` 재실행(main `c8ae185`) | **실패 있음.** 실패한 test는 그것만 다시 실행하면 통과(`ImportArtifactUploadMainRejectsInvalidStartup`은 두 번째 시도) |
| `-race` | 미실행(로컬 Windows). Linux CI 몫 |
| Core→Go→Compute 실제 경로, 실제 Auth 함수·권한, 운영 DB migration | 미실행 |

실패는 실행마다 다른 test에서 났다. 확인한 메시지는 loopback `listen`·`connect`의 Windows `os_error 10014`, DB 연결 확인·fixture
준비 실패, 발행 fixture의 `receive`/`poll`이 `false`인 경우다. 앞의 것은 socket 계층 오류지만 나머지의 원인은 확인하지
못했다. 이 단위의 test도 fixture 준비 단계에서 같은 방식으로 간헐 실패했고 접수 동작의 단언이 실패한 적은 마지막 작성본
기준으로 없다. 여러 package를 병렬로 돌리면 실패가 더 많았다.

이후 main `28911c7`(#295) 위로 다시 옮겨 `go build`, `go vet`, `internal/architecture`, `analysis/...`, `platform/config`,
이 단위의 통합 test(`-run Analysis`), `bookdeletion -run Inventory`를 확인했다. 통합 test는 위와 같은 fixture 준비 실패가
섞였고 재실행에서 통과했다. 전체 suite는 이 기준에서 다시 실행하지 않았다.

## 열기 전에 남은 것

접수를 사용자에게 열 수 없는 이유다.

- **삭제 정리가 없다.** Account·Book 삭제 접수는 Run을 세지만 [삭제 Worker](BOOK_DELETION_COMPUTE_RUNTIME_CHECKPOINT.md)는
  Analysis 범위가 있으면 보류하므로 그 삭제는 끝나지 않는다. Session 삭제는 Book에 Run이 하나라도 있으면 거절한다
  ([`run_count = 0`](../migrations/analysis/0002_session_deletion_inventory.sql)). Run은 Revision ID를 저장하므로 Session별
  집계를 만들 수 있다. Run·Dispatch·key의 중단과 삭제를 함께 구현해야 한다.
- 상태·목록 조회, owner HTTP, Core 중계.
- Worker(입력 artifact, Compute 제출·poll, 준비 기한, 결과 발행, 최신 포인터).
- 결과 조회 채택, ADR-104의 V2 활성화, Auth의 Member 잠금 함수.

## 정책에 확인할 것

- `deletionGeneration`: 정책은 Run의 실행 차단 값이라고만 적는다. Session과 Book의 generation을 **둘 다** 저장했고 어느 값으로
  실행을 막을지는 정하지 않았다.
- 기간 표기: `.000Z`나 `+00:00`은 ADR-069의 canonical 규칙에 따라 `ErrInvalidConfig`다. 접수가 표기를 정규화해야 하는지는
  정하지 않았다.
- 상위 정리(purge)가 끝나 Revision 행이 없으면 소유 근거가 없어 `410`이 아니라 `404`에 해당한다.
