# Analysis 접수와 Run 저장 격리 구현 검증

Context [ADR-102 접수 정책](https://github.com/refinvest-dev/context/blob/c8d2f32/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md) 가운데
접수(`runTradingAnalysis`)의 저장까지를 격리 구현했다(2026-12-23). **Main·HTTP·Worker에 연결하지 않았고 접수는 열려 있지
않다.** 상태·목록 조회와 owner HTTP는 [후속 단위](ANALYSIS_HTTP_VERIFICATION.md)에서 격리 구현했다.
Worker, Compute 호출, 결과 발행은 없다. 어떤 환경에도 migration을 적용하지 않았고 V2
선택과 배포 설정 값도 바꾸지 않았다. 같은 날 [context#118](https://github.com/refinvest-dev/context/pull/118)이 채택한
[분석 기간 표기와 정규화](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#분석-기간-표기와-정규화)를
반영했다.
(후속 2026-12-26: [API Main의 선택 설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)이 생겼다. 기본은 꺼짐이며 접수는 여전히 열려 있지 않다.)

## 설계

| 항목 | 내용 |
|---|---|
| 호출 | [`contract/admission`](../internal/modules/analysis/contract/admission/admission.go)의 `Admit(ctx, Command) (Run, error)` |
| Command | owner, 위임의 Member revision, Revision ID, `Idempotency-Key`, `analyticsVersionSet`(생략 가능), `analysisConfig`, `publishAsLatest`(생략은 true) |
| Result | 현재 Run(ID, Book, Revision, 상태·단계, 고정한 VersionSet·config·hash, quality, 시각, 실패). `retryOf`는 저장만 한다 |
| Domain | [`analysis/internal/domain`](../internal/modules/analysis/internal/domain/run.go) `Run`, `analysisLogicalKey` |
| Use Case | [`Admit`](../internal/modules/analysis/admission/internal/application/admit.go). 형식 확인과 ID 발급은 Tx 밖, 나머지는 Tx 하나 |
| Record contract | [`contract/analysisadmission`](../internal/modules/tradingrecord/contract/analysisadmission/source.go) `LockSource`와 거래 수를 세는 `CountTrades`(후속). [PostgreSQL 구현](../internal/modules/tradingrecord/analysisadmission/internal/adapter/postgres/source.go) |
| 저장 | [`0003`](../migrations/analysis/0003_run_identities_book_deletion_inventory.sql) identity, [`0004`](../migrations/analysis/0004_run_admission.sql) Run·Dispatch·key. [Record 등록 Guard](../migrations/tradingrecord/0011_run_identity_guard.sql) |
| 조립 | [`bootstrap.NewAnalysisAdmission`](../internal/bootstrap/analysis_admission.go). Main은 [`analysisAdmissionEnabled`](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)일 때만 부른다 |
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
5. 없으면 승인 VersionSet, tzdb version, V2 보충 입력과 [기간의 거래 수](ANALYSIS_TRADE_LIMIT_VERIFICATION.md)를 확인하고 identity → Run → Dispatch → key를 저장한다. 실패 Run이
   있으면 가장 늦은 것을 `retry_of_run_id`에 둔다.

`analytics_version_set`과 config는 JCS 문서를 `text`로 저장한다. logical key는 `FAILED`가 아닌 행에만 유일하다.

### 분석 기간 표기

접수 요청의 `analysisPeriod` 두 값은 오프셋이 있는 RFC 3339를 받아 UTC canonical로 바꾼다. 저장·hash·logical key·같은 key의
비교는 바꾼 값을 쓰므로 같은 순간의 다른 표기는 같은 요청이다. 반올림·절단은 하지 않는다.
[`ParseRequestedConfig`](../internal/modules/analysis/internal/domain/config.go)만 정규화하며, 저장한 config와 분석 입력이 읽는
`ParseConfig`는 canonical만 받는다.

| 입력 | 결과 |
|---|---|
| 문자열이 아님, date-time이 아님(없는 날짜 포함), 오프셋 없음 | `ErrInvalidArgument`(정책의 `400`) |
| 소문자 `t`·`z`, 공백 구분자, `-00:00` | `ErrInvalidArgument`. 정책 본문에는 없고 context#118 설명에 `400`으로 적혀 있다 |
| 소수부 6자리 초과, 초 `60`, UTC 연도가 `0001`~`9999` 밖, start가 end보다 작지 않음 | `ErrInvalidConfig`(정책의 `422`) |

두 값의 표기를 먼저 확인한 뒤 뜻을 확인한다.

### 요청 모양과 값의 뜻

2026-12-25에 Context의 2026-12-24 보충([요청 값의 고정](https://github.com/refinvest-dev/context/blob/5bfd9f8/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#요청-값의-고정))을
반영했다. `ParseRequestedConfig`는 config 전체의 모양을 먼저 확인한 뒤 값의 뜻을 확인한다. 한 요청에 둘 다 있으면 모양 오류다.

| `analysisConfig`와 `analysisPeriod`·`metricMinimums`·`findingMinimums` | 결과 |
|---|---|
| 필수 property 누락, schema에 없는 property, `null`(`timezoneDatabaseVersion`의 `null` 포함) | `ErrInvalidArgument`(정책의 `400`) |
| schema와 다른 JSON 타입. 정수 자리의 소수·지수 표기(`1.5`, `1.0`, `1e0`) 포함 | `ErrInvalidArgument` |
| 같은 property의 반복 | `ErrInvalidArgument`. 정책에 없는 항목이며 본문 최상위의 반복 field처럼 다룬다 |
| 다른 enum 값, 최솟값 미달, 안전 정수 범위 밖, 알 수 없는 timezone, 빈 `timezoneDatabaseVersion`, 빈·뒤집힌 기간 | `ErrInvalidConfig`(정책의 `422`) |

생략할 수 있는 `timezoneDatabaseVersion`은 누락이 아니다. 저장한 config와 분석 입력이 읽는 `ParseConfig`는 바꾸지 않았다.
HTTP 오류 표도 바꾸지 않았다. 위 `ErrInvalidArgument`는 기존대로 `400 REQUEST_INVALID`다.

### 오류

`ErrInvalidArgument`, `ErrInvalidKey`, `ErrInvalidConfig`, `ErrVersionUnavailable`, `ErrInputUnavailable`, `TooManyTrades`(거래 수와 한도), `ErrNotFound`,
`ErrDeleted`, `ErrPayloadConflict`, `ErrStateConflict`, `ErrConcurrent`(40001·40P01), `ErrAuthorityDenied`,
`ErrAuthorityUnavailable`, `ErrIntegrity`, `ErrUnavailable`, `ErrOutcomeUnknown`. HTTP 상태·코드는
[HTTP 단위](ANALYSIS_HTTP_VERIFICATION.md#http)가 ADR-102 오류 표로 옮긴다. commit 결과를 모르면 `ErrOutcomeUnknown`이며 같은 key와 입력으로 다시 부른다.

### 설정

| 환경 변수 | 뜻 |
|---|---|
| `TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE` | 승인한 `analyticsVersionSet` 하나(64 KiB 이하). 선언한 hash가 계산값과 다르면 조립을 거절한다 |
| `TRADING_REVIEW_ANALYSIS_TIMEZONE_DATABASE_VERSION` | 새 Run에 고정하고 명시 값과 비교하는 version |
| `TRADING_REVIEW_ANALYSIS_PREPARATION_TIMEOUT` | 접수부터 Compute job 확인까지의 기한. 생략하면 `1h` |
| `TRADING_REVIEW_ANALYSIS_MAX_TRADES` | 새 Run의 분석 기간에 허용하는 거래 수(양의 정수). 기본값이 없고 없으면 조립을 거절한다. [값의 근거](ANALYSIS_TRADE_LIMIT_VERIFICATION.md#권장-값) |

`implementationDigest`가 Compute 배포와 같은지는 운영이 맞춘다. Go는 대조하지 않는다.

## 수용 조건과 결과

격리 PostgreSQL 17.6(Windows, loopback `refinvest_integration`, 이 작업 전용 cluster)에서 Go가 직접 발행한 V2 Revision으로
확인했다.

| ID | 조건 | 결과 | 증거 |
|---|---|---|---|
| ANA-A01 | 고정 vector의 `analyticsVersionSetHash`·`analysisLogicalKey`를 다시 만든다 | 통과 | [domain test](../internal/modules/analysis/internal/domain/run_test.go), [vector 사본](../internal/modules/analysis/admission/testdata/README.md) |
| ANA-A02 | 접수는 identity·Run·Dispatch·key를 한 Tx에 남기고 거절은 아무것도 남기지 않는다 | 통과 | [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_admission_test.go) |
| ANA-A03 | 같은 key·같은 요청은 원 Run(`FAILED` 포함), 다른 요청은 충돌 | 통과 | 같은 파일 |
| ANA-A04 | 새 key는 진행·완료 Run에 결속, 의도가 다르면 충돌, 실패 뒤에는 `retryOf`를 가진 새 Run | 통과 | 같은 파일. 완료·실패 상태는 Worker가 없어 SQL로 만들었다 |
| ANA-A05 | 승인 밖 VersionSet, 다른 tzdb·잘못된 config, V1·불완전 보충 입력을 거절하고 ReviewUnit 0개 V2는 접수 | 통과 | 같은 파일. 손상 상태는 trigger를 끄고 만들었다 |
| ANA-A06 | 부재·타인·다른 표기의 ID는 `ErrNotFound`, 비활성·삭제 대기·tombstone은 `ErrDeleted`, 원본만 삭제는 허용 | 통과 | 같은 파일 |
| ANA-A07 | 같은 입력의 동시 접수(다른 key 3개, 같은 key 3개)는 Run 하나 | 통과 | 같은 파일. Account control 잠금 뒤에 모두 줄 세운 다음 풀었다 |
| ANA-A08 | commit 미전송·응답 유실에서 `ErrOutcomeUnknown`, 같은 key 재호출로 Run 하나 | 통과 | 같은 파일, wire fault injection |
| ANA-A09 | Book·Account·Session 삭제와의 두 commit 순서와 잠금 대기 | 통과 | [삭제 경합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_admission_deletion_test.go), production 삭제 접수 조립 |
| ANA-A10 | 기간 표기를 UTC canonical로 정규화하고 `400`·`422` 대상을 나눠 거절하며, 다른 표기의 재호출은 원 Run | 통과 | [parser test](../internal/modules/analysis/internal/domain/config_test.go), [Use Case test](../internal/modules/analysis/admission/internal/application/admit_test.go), 통합 test의 `respelled` |
| ANA-A11 | `analysisConfig`의 모양 오류는 `400`, 값의 뜻 오류는 `422` | 통과(2026-12-25) | [parser test](../internal/modules/analysis/internal/domain/config_test.go)의 모든 property·깊이, [Use Case test](../internal/modules/analysis/admission/internal/application/admit_test.go), [HTTP 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_http_test.go) |

ANA-A09의 삭제별 결과(삭제 정리 후속 반영):

| 삭제 | 접수가 먼저 | 삭제가 먼저 |
|---|---|---|
| Book·Account·Session | 삭제가 Run을 1개로 센다. 이후 접수는 `ErrDeleted` | 접수가 `ErrDeleted`, 행 없음 |

접수를 구현한 시점의 Session 삭제는 Run이 있으면 `ErrUnavailable`로 거절했다. 위 표는 그 뒤의 동작이다.

### 검사

Go 1.27.4 windows/amd64에서 2026-12-23에 실행했다.

| 검사 | 결과 |
|---|---|
| `gofmt`(LF 정규화), `go build ./...`, `go vet ./...`, 문서 링크(`--changed`) | 통과 |
| `go mod tidy -diff` | 줄끝(CRLF) 차이만 있음. `go.mod`·`go.sum`은 바꾸지 않음 |
| `go test -p 1 -count=1 ./...`(격리 DB 필수, main `c2a4ec8` #298 위) | **실패 있음.** `importcreate`·`bookdeletion`은 Go 기본 10분 제한에 걸렸고, 59개 package는 통과, `bootstrap`·`booklist`·`platform/database`·`platform/httpserver`에서 일부 test 실패 |
| `importcreate`·`bookdeletion`(`-timeout 40m`) | **실패 있음.** 끝까지 실행해 8개 test 실패. 이 단위의 test는 모두 통과 |
| 위 두 실행에서 실패한 test를 하나씩 재실행 | 모두 통과. 여러 번 시도한 것이 있음(최대 6회) |
| 기간 표기 반영 뒤 `internal/architecture`, `analysis/...` | 통과(고정 vector 포함) |
| 기간 표기 반영 뒤 통합 test(`-run Analysis`) | 3회 중 2회 전부 통과. 1회는 하위 test 하나가 발행 fixture에서 실패 |
| `-race` | 미실행(로컬 Windows). Linux CI 몫 |
| Core→Go→Compute 실제 경로, 실제 Auth 함수·권한, 운영 DB migration | 미실행 |

실패는 실행마다 다른 test에서 났다. 확인한 메시지는 loopback `listen`·`connect`의 Windows `os_error 10014`, DB 연결 확인·fixture
준비 실패, 발행 fixture의 `receive`·`tick`·`poll`이 `false`인 경우다. PostgreSQL 자체도 한 번 `could not listen ... Bad address`로
시작하지 못해, socket 오류는 이 코드 밖 장비에서도 난다. 나머지 실패의 원인은 확인하지 못했다. 이 단위의 test도 fixture 준비
단계에서 같은 방식으로 간헐 실패했고 접수 동작의 단언이 실패한 적은 마지막 작성본 기준으로 없다.

[요청 모양과 값의 뜻](#요청-모양과-값의-뜻)은 같은 장비에서 2026-12-25에 작업 전용 PostgreSQL 17 cluster로 확인했다.
`main` `e467cf0` 위의 작업본이다.

| 검사 | 결과 |
|---|---|
| `gofmt`(LF 정규화), `go build ./...`, `go vet ./...`, `internal/architecture`, 문서 링크(`--changed`) | 통과 |
| `go test -count=1 ./internal/modules/analysis/...` | 통과 |
| 통합 test(`importcreate`, `-run 'Analysis(Admission\|HTTP)'`) | 통과. 전체 suite 전에 1회 |
| `go test -p 1 -count=1 -timeout 40m ./...`(격리 DB 필수) 2회 | **2회 모두 실패. 전체 통과를 확인하지 못했다.** 1차 60개 package 통과·7개 실패(최상위 test 190개), 2차 52개 통과·15개 실패(588개) |
| 실패 뒤 재실행 | 2차 전에 빠른 package 5개를 최대 3회 재실행해 `platform/database`·`platform/identity`·`owneradmission`은 통과, `receiptstorage`·`bootstrap`은 실패. 2차 뒤 위 통합 test를 5회 재실행해 **모두 실패** |
| `-race`, Core→Go 실제 경로 | 미실행 |

실패 message의 대부분은 DB 연결 실패(`integration DB identity verification failed`)와 loopback `bind`·`listen`의 Windows
`os_error 10014`다. 1차 뒤에는 이 작업이 시작하지 않은 `docker stats` process 약 1,900개가 남아 장비의 메모리가 부족했다.
이를 정리하고 가용 가상 메모리를 약 18 GB로 만든 2차에서도 연결은 실패했다. loopback `bind` 100회의 성공 수는 1~100으로
흔들렸고 원인은 확인하지 못했다. 바꾼 code를 부르는 test는 `analysis/...`와 `importcreate`의 접수 계열이며, 통합 test의 통과는
1차 전의 1회가 전부다. 전체 suite의 회귀 여부는 CI에 남는다.

## 열기 전에 남은 것

접수를 사용자에게 열 수 없는 이유다.

- **삭제 정리는 발송한 적 없는 Run까지다.** 후속 [삭제의 Run 정리](ANALYSIS_RUN_DELETION_VERIFICATION.md)에서 Session·Book·
  Account 삭제가 그런 Run·Dispatch를 지우고 key를 폐기한다. Worker가 진행시킨 Run은 여전히 삭제를 보류시키므로 Worker
  단위에서 정리를 넓혀야 한다.
  (후속: 보낸 Run은 [U4](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md), 결과가 있는 Run은 [U8](ANALYSIS_RESULT_STORAGE_VERIFICATION.md)이 더했다.)
- Core 중계. Main 선택은 [후속](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)에서 더했다(기본 꺼짐).
- (완료) Worker(입력 artifact, Compute 제출·poll, 준비 기한, 결과 발행, 최신 포인터): [U12](ANALYSIS_PIPELINE_VERIFICATION.md). 모드는 기본 꺼짐이다.
- ADR-104의 V2 활성화, 다섯 결과 조회의 실제 수용, Auth의 Member 잠금 함수.

## 정책에 확인할 것

- `deletionGeneration`: 정책은 Run의 실행 차단 값이라고만 적는다. Session과 Book의 generation을 **둘 다** 저장했고 어느 값으로
  실행을 막을지는 정하지 않았다.
- 기간 표기: 소문자 `t`·`z`, 공백 구분자, `-00:00`의 거절은 context#118 설명에만 있고 정책 본문에는 없다.
- 상위 정리(purge)가 끝나 Revision 행이 없으면 소유 근거가 없어 `410`이 아니라 `404`에 해당한다.
