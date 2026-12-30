# API/Worker 실행 기반

기본 실행은 health-only다. 후속 [두 metadata GET의 명시 TLS Main/서비스 검증](../../engineering/OWNER_QUERY_RUNTIME_VERIFICATION.md)에서
Account/Book 조회·인증·Core 위임/authority를 연결했다. Compute dispatch·migration·운영 인계는 별도다. 전체 목표 구조는 [01번](01-structure.md), 업무 경계는 context 정본을 따른다.
실행 증거와 미검증 범위는 [검증 기록](../../engineering/RUNTIME_FOUNDATION_VERIFICATION.md)에 둔다.
후속 기능 연결은 [ADR-0007](../adr/0007-capability-startup-and-activation.md)을 따른다. [현재 Main 수명 검증](../../engineering/STARTUP_LIFECYCLE_VERIFICATION.md)은 설정 snapshot·단일 startup/cleanup의 기술 적용이며 업무 readiness/운영 수용과 구분한다.

## 현재 패키지와 책임

```text
cmd/api, cmd/worker          signal → bootstrap.Main → exit code
internal/bootstrap          역할별 조립·listener·공통 자원 수명
internal/platform/config    명시 환경 설정·값을 숨긴 검증 오류
internal/platform/logging   JSON slog·민감한 원문 없는 HTTP 내부 오류
internal/platform/database  pool·Runner·명시 Scope·기술 DB readiness
internal/platform/httpserver admission 중단·제한된 drain·handler join
internal/architecture       현재 production 직접 import 검사
internal/testsupport/postgres 테스트 전용 DB/schema fixture
```

빈 업무 모듈·contract·adapter는 만들지 않는다. bootstrap은 pool을 생성·보관·종료하는 composition
책임 때문에 `*pgxpool.Pool`을 보관한다. SQL/업무 판단은 넣지 않는다. platform 타입을 domain,
application, port, 모듈 contract에 전달하는 예외가 아니다.

## 시작과 설정

Go 1.27.3과 PostgreSQL 17로 검증한다. API/Worker의 `bootstrap.Main`은 실행 디렉터리의 `.env`를
선택적으로 읽는다. 우선순위는 **명시된 process 환경변수 → .env → 기본값**이다. process 값이 빈 문자열이어도
파일 값으로 대체하지 않는다. 필수 값이 비어 있거나 형식이 잘못되면 시작을 거절한다. `.env`가 없으면
process 환경변수만 사용하고, 존재하는 파일의 읽기/문법 오류는 무시하지 않는다.

[.env.example](../../.env.example)을 참고해 private `.env`의 `TRADING_REVIEW_DATABASE_URL`을 설정한다.
example의 DB URL은 비어 있어 그대로 복사한 것만으로는 기동되지 않는다. 실제 credential은 커밋하지 않는다.
`.env`/`.env.*`는 Git에서 제외하고 `.env.example`은 추적한다. secret manager나 배포 환경의 process
환경변수 공급도 계속 사용할 수 있다. runtime URL과 테스트 전용 `TRADING_REVIEW_TEST_DATABASE_URL`은 별개이며
테스트 URL은 이 로더로 테스트 프로세스에 주입하지 않는다.

Main은 `config.ReadSettings(path, lookup)`을 한 번 호출하고 `settings.Runtime(role)`로 typed Config를 만든다.
Settings는 지원 key의 process/파일 값을 private map에 고정한다. `settings.ImportPins()`도 같은 입력을 사용하며
각 accessor는 파일/환경을 다시 읽지 않는다. process 입력을 순서대로 읽어 고정하는 것이며 OS 환경 전체의 원자 snapshot 보장은 아니다.
지원 설정을 추가할 때는 Settings의 key 목록과 비기본값 consumer 일치 검사를 함께 갱신한다.

기존 `config.LoadWithDotEnv`/`LoadImportPinsWithDotEnv`는 각각 ReadSettings를 한 번 사용하는 호환 wrapper다.
두 wrapper를 따로 호출하면 같은 snapshot을 공유하지 않는다. 하나의 startup에서 여러 typed 설정이 필요하면 Settings를 공유한다.
기존 순수 `config.Load`/`LoadImportPins`의 lookup API와 검증은 유지한다. cmd/업무 계층에서 파일을 읽거나 process 환경을 수정하지 않는다.
명시적인 Config를 받는 `bootstrap.Run`이나 순수 lookup용 `config.Load`는 자동 파일 로딩을 하지 않는다.
상위 디렉터리·binary 위치를 탐색하지 않고 `.env.local` 등 다른 파일을 자동 병합하지 않는다.

### 지원하는 로컬 .env 구문

- UTF-8(첫 BOM 허용), LF/CRLF, 빈 줄·`#` 주석, `KEY=value`, 선택적 `export KEY=value`를 지원한다.
- key는 `[A-Za-z_][A-Za-z0-9_]*`다. 같은 파일의 중복 key는 오류이며 partial 설정은 반환하지 않는다.
- unquoted/single-quoted/double-quoted 값을 지원한다. single quote는 literal이다. double quote에서는
  `\n`, `\r`, `\t`, `\"`, `\\`만 해석한다. 닫는 quote 뒤에는 공백/주석만 허용한다.
- unquoted `#`는 값의 시작이나 공백/tab 뒤에 있을 때 주석이다. URL 내부의 `#`를 임의로 잘라내지 않는다.
- `$NAME`, `${NAME}`, `$(command)`는 literal이며 변수·명령 확장을 하지 않는다. multiline 값은 지원하지 않는다.
- 파일 전체를 64 KiB로 제한하며 invalid UTF-8/NUL·닫히지 않은 quote·지원하지 않는 escape를 거절한다.
- 오류에는 안전한 분류와 필요한 경우 line 번호만 포함한다. key·값·파일 원문·private path·raw I/O 원인을 노출하지 않는다.

이 구문은 이 서비스의 제한된 로컬 설정 형식이며 모든 dotenv dialect를 지원한다는 뜻이 아니다.
실행/검증 범위는 [.env 검증 기록](../../engineering/DOTENV_LOADING_VERIFICATION.md)을 따른다.

```sh
go build -o trading-review-api ./cmd/api
go build -o trading-review-worker ./cmd/worker
# TRADING_REVIEW_DATABASE_URL을 환경에 설정한 후 각 binary 실행
```

아래 시간은 실행 기반의 조정 가능한 기본값이다. 정규화/분석의 장기 Run deadline이나 운영 SLO를
승인한 값이 아니다. 업무 요청 timeout·Run deadline·사용자 취소는 [05번](05-runtime.md)을 따른다.

| 환경 변수 | 기본값/의미 |
|---|---|
| `TRADING_REVIEW_DATABASE_URL` | 필수. PostgreSQL URL; 로그/오류 응답에 노출하지 않음 |
| `TRADING_REVIEW_API_ADDR` | `127.0.0.1:8091` |
| `TRADING_REVIEW_WORKER_ADDR` | `127.0.0.1:8092`, 독립 운영 HTTP listener |
| `TRADING_REVIEW_LOG_LEVEL` | `INFO`, 표준 slog level |
| `TRADING_REVIEW_DB_MAX_CONNS` | `10`, 프로세스별 pool 최대 connection 수 |
| `TRADING_REVIEW_STARTUP_TIMEOUT` | `5s`, pool/Runner·health handler 준비부터 listener bind/공개 전 확인까지의 단일 예산 |
| `TRADING_REVIEW_PROBE_TIMEOUT` | `2s`, API readiness DB Tx |
| `TRADING_REVIEW_TX_CLEANUP_TIMEOUT` | `5s`, 요청 취소와 독립된 rollback cleanup |
| `TRADING_REVIEW_READ_HEADER_TIMEOUT` | `5s`, HTTP header 읽기 |
| `TRADING_REVIEW_WRITE_TIMEOUT` | `10s`, HTTP response write 시간 제한 |
| `TRADING_REVIEW_IDLE_TIMEOUT` | `30s`, keep-alive 유휴 시간 |
| `TRADING_REVIEW_DRAIN_TIMEOUT` | `10s`, 수락한 HTTP 요청의 graceful drain |
| `TRADING_REVIEW_FORCE_JOIN_TIMEOUT` | `10s`, connection Close 뒤 handler join 추가 대기 |

주소 port는 숫자 `0..65535`를 허용한다. `0`은 로컬 테스트용 임시 port다. timeout은 양수여야 한다.
프로세스 시작에서 role·주소·pool limit·시간 설정을 검증하고 Run→prepareRuntime이 하나의 유한 startup parent를 만든다.
open은 이 parent를 빌려 pool/Runner·health handler를 준비하고, 같은 parent로 net.ListenConfig.Listen을 호출한다.
bind 전후 취소/만료를 확인하며 준비 함수는 반환 전에 startup child를 취소한다. handler는 process/요청 Context로 별도 실행한다.
bind/후속 취소 실패는 소유 pool·listener를 정리하고 Serve를 시작하지 않는다. bind가 만든 소켓과 HTTP Serve 시작을 구분한다.
실패 시 이미 연 자원을 정리하고 종료 코드 1을 반환한다. API는 Worker 전용 설정을 요구하지 않는다.

## Owner read의 명시 선택

[목록 Main 검증](../../engineering/ACCOUNT_LIST_RUNTIME_VERIFICATION.md)의 보호된 JSON 선택을 사용한다.
`TRADING_REVIEW_API_MODE=owner-query`·`TRADING_REVIEW_OWNER_QUERY_FILE`은 기존 입력이다.
새 optional boolean `metadataEnabled`(기본 true)·`accountListEnabled`(기본 false)는 route 선택,
caller의 `readAllowed`·optional `listAccountsAllowed`(기본 false)는 서비스 권한이다.
목록 전용은 metadataEnabled=false/accountListEnabled=true와 별도 목록 권한을 모두 명시한다.
세 선택 조합이 하나의 Gate/authority client/소유 close를 공유하며 기본 API health-only·Worker standby는 유지한다.
분석 접수·조회의 두 선택(기본 꺼짐)과 권한은 [설정 설명](../design/owner-query-runtime.md#분석-접수조회-선택)을 따른다.

## Import pin의 명시 설정·준비

[36번](36-import-bootstrap-preparation.md)의 config.ImportPins와 LoadImportPins/LoadImportPinsWithDotEnv는
Import capability를 명시적으로 조립하는 호출자만 사용한다. 네 입력은 모두 필수이며 기본 승인/경로/timeout은 없다.
Main은 [Import 생성의 명시 선택](../../engineering/IMPORT_CREATE_RUNTIME_VERIFICATION.md)에서 같은 설정 snapshot의 pin 입력을 읽는다. health-only API와 Worker는 pin 설정 없이 실행한다.
공통 dotenv parser/우선순위는 위 규칙을 재사용하며 기존 .env/.env.example은 변경하지 않았다.

PrepareImportCreator는 호출자가 전달한 유한 parent 아래 파일 준비·root 조립을 수행하며 pool을 빌려 쓴다.
Main의 health-only 자원/listener 수명은 현재 구현했지만 실제 pin/Import capability의 Main 연결과 업무 readiness는 미구현이다.
[실제 검사/잔여 IRT](../../engineering/IMPORT_PIN_BOOTSTRAP_VERIFICATION.md)를 따른다.

## 운영 endpoint와 준비 상태

| 역할 | `GET/HEAD /livez` | `GET/HEAD /readyz` |
|---|---|---|
| API | 200 | DB가 read-write READ COMMITTED Tx를 완료하면 200, 실패/종료 중 503 |
| Worker 기본 모드 | 200 | 503. 등록 job이 없는 standby |
| Worker raw-upload-recovery | 200 | 최근 복구 배치 성공 및 DB 기술 probe 성공 시 200 |
| Worker book-deletion | 200 | 최신 작업 조회·처리가 정상이고 DB 기술 probe 성공 시 200. 세부 기준은 [Book 삭제 실행](../../engineering/BOOK_DELETION_WORKER_RUNTIME.md) |
| Worker raw-artifact-deletion | 200 | book-deletion과 같은 기준. 세부 기준은 [Raw-only 삭제 실행](../../engineering/RAW_ARTIFACT_DELETION_WORKER_RUNTIME.md) |
| Worker import-session-deletion | 200 | book-deletion과 같은 기준. 지원 범위는 [ImportSession 삭제 Worker 검증](../../engineering/IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md) |
| Worker analysis | 200 | 모든 job의 최신 tick이 성공하고 DB 기술 probe 성공 시 200. 큰 Revision의 첫 준비가 끝나기 전에는 503이다([검증 기록](../../engineering/ANALYSIS_WORKER_VERIFICATION.md)) |

응답은 `{"status":"ok"}` 또는 `{"status":"not_ready"}`이며 `Cache-Control: no-store`다.
HEAD에는 본문이 없다. DB 상세·URL·driver 오류를 응답하지 않는다. readiness는 business table,
migration version, 사용자 인증, Compute 연결을 검사하지 않는다. 제품 트래픽 허용의 근거로 쓰기
전에 실제 모듈 readiness와 인증·wire gate를 추가해야 한다. 운영 endpoint는 업무 API 계약이 아니며
현재 기본 loopback listener의 배포 접근 정책도 후속 확정한다.

실제 기능 연결 시에는 ADR-0007에 따라 필수 capability 준비 완료·bounded 기술 DB probe·비draining을 readiness로 확인한다.
사용자별 authority/소유권/Guard는 요청에서 검증하며 초기 readyz가 Core 사용자 authority/Compute liveness를 원격 조회하지 않는다.
authority 장애면 해당 요청을 안전한 의존성 실패로 거절한다. ready 200은 개별 요청의 접근 허용/전체 외부 경로 성공을 보장하지 않는다.
Compute를 제출하지 않는 Create의 ready에 순간 Compute 가용성을 추가하지 않으며 실제 Validate/실행 admission의 지원/차단 검증은 별도다.
위는 실제 업무 capability 연결의 후속 정책이다. health handler는 startup에서 한 번 조립한다. Worker의 기본 standby와 명시 복구 모드는 위 표의 readiness 조건을 각각 따른다.

기본 Worker는 `worker_standby`/`no_jobs_registered`를 기록한다. 운영 활성화 조건은 기능별로 적용한다.

### Raw upload recovery Worker

`TRADING_REVIEW_WORKER_MODE=raw-upload-recovery`를 명시한 Worker만
[후보 원장 복구](../design/importing-storage/artifacts-publication-and-ack.md#프로세스-중단-뒤-후보-재조정)를 실행한다.
`TRADING_REVIEW_RAW_RECOVERY_ROOT`에 준비된 로컬 저장소의 절대 경로,
`TRADING_REVIEW_RAW_RECOVERY_STORAGE_ID`에 그 root에 영속화된 UUID를 설정한다.
Worker는 기존 root와 파일 구조를 확인하며 새 root나 UUID를 생성하지 않는다.
이 작업의 조립에는 업로드 키 제공자나 Snowflake ID 발급이 필요하지 않다.

시작 시 기존 DDL, 쓰기 가능한 primary, Object 참조와 ImportSession·Book tombstone 조회, 후보 조회·변경·삭제 권한을 확인한다.
후보 조회 권한에는 `import_session_id` column이 포함되므로 column 단위로 권한을 준 role은 이를 추가해야 시작한다.
RLS가 참조나 tombstone을 가리는 실행은 오류로 처리한다. 시작 확인은 후보를 처리하거나 migration을 적용하지 않는다.
[PostgreSQL 권한 확인 함수](https://www.postgresql.org/docs/17/functions-info.html#FUNCTIONS-INFO-ACCESS-TABLE)

[Worker loop](../../internal/bootstrap/raw_recovery_worker.go)는 listener 준비 후 첫 배치를 실행한다.
배치 안에서 설정된 개수만 처리하고, 한 배치가 끝난 뒤 interval을 기다려 다음 배치를 시작한다.
앞선 후보가 반복 실패해도 후속 후보를 처리하고 순회가 끝나면 누락된 후보를 다시 확인한다.
`TRADING_REVIEW_RAW_RECOVERY_BATCH_SIZE`, `TRADING_REVIEW_RAW_RECOVERY_BATCH_TIMEOUT`,
`TRADING_REVIEW_RAW_RECOVERY_INTERVAL` 기본값은 각각 20개, 10초, 1분이다.
업로드 후보의 만료 기간과 이 값들은 별개다. 최근 배치 실패나 아직 배치 성공이 없으면 ready는 503이다.
오류 로그에는 고정 코드와 완료 건수만 기록한다.

종료 또는 listener 실패 시 신규 배치를 중단하고 실행 중인 DB·파일 작업의 Context를 취소한다.
`TRADING_REVIEW_FORCE_JOIN_TIMEOUT` 내에 Worker가 합류한 뒤 저장소 핸들과 DB pool을 닫는다.
합류 시간이 초과되면 리소스를 열린 채 프로세스 실패를 반환한다.
[통합 검증](../../internal/bootstrap/raw_recovery_worker_test.go)에서 실제 PostgreSQL과 준비된 임시 root로
Main 시작, 주기적 복구, 저장소 격리, 읽기 전용 DB 거절, 배치 timeout 재시도와 종료 순서를 확인했다.
운영 DDL 적용·역할/마운트 인계와 기존 Core 정리 종료 증거는 별도다.

### 삭제 Worker

`book-deletion`, `account-deletion`, `raw-artifact-deletion`, `import-session-deletion`은 각각 독립적으로 선택한다. 네 모드는 같은 loop의
종료·readiness 처리와 Compute·로컬 저장소 어댑터를 사용하며 각자의 원 요청과 lease를 선점한다.
[Book 실행 검증](../../engineering/BOOK_DELETION_WORKER_RUNTIME.md),
[Account 실행 검증](../../engineering/ACCOUNT_DELETION_WORKER_RUNTIME.md),
[Raw-only 실행 검증](../../engineering/RAW_ARTIFACT_DELETION_WORKER_RUNTIME.md),
[ImportSession 실행 검증](../../engineering/IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)에 설정과 지원 범위를 기록했다.
Raw-only를 뺀 세 모드는 Go 분석 입력 root(`{prefix}ANALYSIS_INPUT_ROOT`)와 분석 migration이 더 필요하다
([U4 설정과 적용 순서](../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md#설정과-적용-순서)). 같은 세 모드는
`migrations/analysis/0012`와 `migrations/tradingrecord/0012`도 필요하다
([U8 적용 순서](../../engineering/ANALYSIS_RESULT_STORAGE_VERIFICATION.md#설정과-적용-순서)). pair를 저장하는 release부터는
`migrations/analysis/0015`도 먼저 적용한다([적용 순서](../../engineering/ANALYSIS_PAIR_READ_VERIFICATION.md#적용-순서)).

### Normalization Worker

`TRADING_REVIEW_WORKER_MODE=normalization`은 submit·poll·결과 발행·ACK·정리를 job별 loop로 실행한다. 삭제 loop와 달리
종료 신호 뒤에도 진행 중인 tick을 `DRAIN_TIMEOUT` 동안 끝낼 수 있게 하고 그 뒤 취소한다. 설정, API의 grant 경로,
켜기 전 조건은 [S6 검증 기록](../../engineering/NORMALIZATION_WORKER_VERIFICATION.md)에 있다. Core의 정규화
scheduler가 같은 DB에서 돌고 있으면 켜지 않는다. Core는 `REFINVEST_TRADING_NORMALIZATION_SCHEDULER_ENABLED=false`로 끈다.

### Analysis Worker

`TRADING_REVIEW_WORKER_MODE=analysis`는 접수한 분석 Run의 입력 준비·job create·poll·취소·결과 수신·발행·ACK를 각각의 loop로 실행하고,
crash가 남긴 임시 입력 파일을 주기적으로 지운다. job loop와 종료 순서는 Normalization Worker와 같은 code다. 사람이 확인해야
하는 상태는 `analysis_operator_required` Error log로 남긴다. `migrations/analysis/0011`~`0015`,
`migrations/tradingrecord/0012`와 결과 ID를 발급할 Snowflake node row가 필요하다. 전체 단계와 추가 설정은
[U12 검증 기록](../../engineering/ANALYSIS_PIPELINE_VERIFICATION.md), 준비·제출의 설정과 API의 입력 grant 경로는
[U5 검증 기록](../../engineering/ANALYSIS_WORKER_VERIFICATION.md)에 있다.

## Startup 실패 진단

Main의 기존 configuration_invalid/CONFIG_INVALID·process_failed/RUNTIME_FAILED 요약은 유지한다.
prepareRuntime은 자원 준비/open 또는 listener I/O 실패에 startup_failed/RUNTIME_STARTUP_FAILED를 추가로 기록한다.
stage는 내부 고정값 resources/listener이며 errors.As로 실제 syscall.Errno가 있을 때만 숫자 os_error_code를 포함한다.
일반 오류에 OS 코드를 추측해 넣거나 err.Error()/unwrap chain·configured address·DB URL·credential을 로그에 넣지 않는다.
이는 운영 로그이며 HTTP 오류 code/schema를 추가하는 정책이 아니다. 반환 오류·취소·cleanup·ready 의미도 유지한다.

[Windows 비교 기록](../../engineering/WINDOWS_LISTENER_DIAGNOSTIC.md)에서 변경 전 코드의 10014와 현재 Main의 listener/10014를 확인했다.
직접 원인을 발생시킨 Windows/Go/Winsock 구성요소는 미확정이다. 실패/성공을 모두 보존하고 Linux CI를 Windows 수용으로 일반화하지 않는다.

## 회원 권한 확인 실패 진단

Core 회원 권한 확인이 결정 없이 끝나면 API는 `authority_check` Warn 로그 한 줄을 남긴다. 공개 응답은 원인을 구분하지 않으므로
운영자는 이 줄로 구분한다. code는 `authority_check_failed` 하나이고 stage가 실패한 단계다.

| stage | 뜻 |
|---|---|
| `prepare` | 보내기 전 실패. 자격 증명이나 요청을 준비하지 못했거나 client가 이미 닫힘 |
| `connect` | 연결을 얻지 못함. 이름 조회, TCP 연결, 연결 상한 대기 |
| `tls` | TLS handshake 실패. 인증서 신뢰 포함 |
| `response` | 연결 뒤 응답이 오지 않거나 본문이 끝나기 전에 끊김 |
| `status` | 200이 아닌 상태 코드 |
| `format` | 200이지만 header나 본문이 이 확인의 응답 형식·결속과 다름 |

- `elapsed_ms`는 확인을 시작한 뒤 걸린 시간이다. 시간 초과는 별도 stage가 아니라 멈춘 단계로 남으며, 이 값이 설정한 timeout에 가깝다.
- `os_error_code`는 errors.As로 실제 syscall.Errno를 찾은 때만, `http_status`는 응답을 받은 때만 넣는다.
- 오류 문자열·URL·token·credential·회원 ID는 넣지 않는다. adapter는 고정 단계와 숫자만 담은 값을 넘기고 bootstrap이 로그를 남긴다.
- 회원 차단 결정과 호출자가 취소한 요청은 남기지 않는다. 확인 도중 요청 기한이 끝난 경우는 남긴다.
- 쓰기의 DB Tx 안에서 하는 회원 revision 재확인은 Core를 부르지 않는다. 그 실패도 503 `AUTHORITY_UNAVAILABLE`이지만 이 로그가 없다.

공개 응답·오류 분류·timeout은 이 로그와 무관하며 실패를 재시도하지 않는다.

## 종료와 자원 수명

`cmd`는 `os.Interrupt`/`SIGTERM`을 process Context로 전달한다. HTTP request Context를 이
Context의 자식으로 일괄 취소하지 않아 수락한 요청이 drain 동안 정상 종료할 수 있게 한다.

```text
process cancel
 → 새 요청 admission 중단 / draining 표시
 → 독립된 DRAIN_TIMEOUT으로 http.Server.Shutdown
 → 기한 초과 시 http.Server.Close로 connection 종료
 → FORCE_JOIN_TIMEOUT 안에서 수락한 handler join
 → handler 종료를 확인한 뒤 pool.Close
```

Go는 임의 goroutine을 강제로 종료하지 못한다. handler가 request Context 취소를 무시해 join하지
않으면 `ErrUndrained`로 종료 코드 1을 반환하고 사용 중일 수 있는 pool을 먼저 닫지 않는다.
이 오류는 main 프로세스의 종료로 수습하는 fatal 경계다. `bootstrap.Run`을 장수 host에 embed해
오류 뒤 계속 운영하는 사용법은 지원하지 않는다. join 대기 goroutine도 해당 process exit까지 남을
수 있다. 향후 streaming/hijacked connection을 도입하면 별도의 추적·취소·join을 먼저 구현한다.

`WriteTimeout`은 handler의 CPU/DB 작업을 강제로 중단하는 기능이 아니다. 업무 endpoint를 추가할
때 inbound에서 요청 Context budget을 정하고 durable admission commit 이후의 Run과 분리한다.
브라우저 연결 종료를 이미 접수된 업무의 취소로 해석하지 않는다.

## 실제 TransactionRunner 사용

[ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 Runner를
[platform/database](../../internal/platform/database/runner.go)에 구현했다. 기본 isolation은 명시
READ COMMITTED이며 다른 isolation은 생성 시 선택한다. 필수 cleanup observer와 유한 timeout을
주입한다. 다음은 **composition/adapter 경계**에서 실제 API를 사용하는 형태다.

```go
runner, err := database.NewRunner(pool, database.Options{
    CleanupTimeout: cfg.CleanupTimeout,
    ObserveCleanup: func(err error) {
        logger.Error("database_cleanup", "code", "rollback_cleanup_failed")
    },
})
if err != nil { return err }

err = runner.Run(ctx, func(txctx context.Context, scope *database.Scope) error {
    // module.go가 같은 scope로 자기 내부 Store/Application을 binding한다.
    // Workflow에는 작은 business capability만 넘긴다. 아직 실제 업무 binding은 없다.
    return scope.Scan(txctx, pool, "SELECT 1", nil, &value)
})
```

예제의 `pool`, `cfg`, `logger`, `value`는 조립부의 기존 변수이며 완전한 프로그램은 아니다.
observer는 신속·비차단이어야 하며 panic/DB I/O/raw driver 오류 로깅을 하지 않는다.
Scope의 Exec/Scan은 nil·종료·다른 pool을 거절하고 Pool fallback을 하지 않는다. Scope는 복사하거나
병렬 사용하지 않는다. private Context marker는 중첩/종료 재사용 거절만 담당하고 Tx lookup으로
의존성을 해석하지 않는다. 새 Background Context의 독립 Tx까지 전역 감지하지는 못한다.

callback 실패/취소/panic은 독립된 유한 cleanup Context에서 rollback을 시도한다. 원래 오류와
cleanup driver/deadline 원인을 보존하고 원래 panic을 전파한다. commit의 known-abort와 UNKNOWN을
구분하며 40003은 UNKNOWN이다. 업무 멱등 key·권위 영속 상태로 UNKNOWN을 복구하는 실제 Use Case와
production DB-only retry는 아직 없다. 자동 재시도를 Runner에 넣지 않는다.

## 로그와 검사 범위

로그는 표준 `slog` JSON을 사용한다. role/address/lifecycle/classified code만 기록하고 DSN,
credential, 원문 SQL/driver 오류, 요청 payload/token을 넣지 않는다. `Config.LogValue`는 role/address만
노출한다. `net/http` 내부 오류 로그도 원문을 버리고 `http_server_error`로 분류한다. 상세 stack은
현재 공개 로그에 남기지 않는다. 안전한 상세 진단·trace middleware는 별도 구현이다.

기존 transaction fixture는 production Runner를 test-only facade로 소비하므로 두 엔진이 갈라지지
않는다. synthetic commit hook은 제거했고 실제 TCP 장애 검증을 유지한다. 40003 검사는 순수 오류
분류 unit test이며 자연 발생 DB 장애 실험이 아니다.

현재 import 검사는 production→experiments/testsupport, cmd의 bootstrap 우회, platform의 업무
역의존, bootstrap의 중첩 internal, 업무 계층의 대표 infrastructure import, Record→Analysis를
검사한다. 모든 허용 import/간접 의존/build-tag 조합을 증명하지 않는다. 모듈 구현 시 검사 범위를
확장하고 기존 실험의 compiler negative fixture와 실제 PostgreSQL 경합 검증을 유지한다.

## 다음 구현 조건

G01은 기술 Runner 포팅까지 진행했다. 실제 모듈 Tx binding·멱등성 복구·환경별 TLS/proxy와
운영 장애 검증은 남아 있다. G02 전체 writer/SQL Guard, G03 pointer/child, G04 ACK/TTL,
G05 인증/wire, G06 migration 인계를 닫지 않는다. Account/Book의 첫 구현 전에 정본 모델·소유권,
실제 table/FK/history와 최소 내부 API 계약을 대조한다. Core/Compute/Member table이나 migration을
자동 이전하지 않는다. ADR-073은 계속 초안이다.

## 참고

- [net/http Server.Shutdown](https://pkg.go.dev/net/http#Server.Shutdown)
- [signal.NotifyContext](https://pkg.go.dev/os/signal#NotifyContext)
- [slog](https://pkg.go.dev/log/slog)
