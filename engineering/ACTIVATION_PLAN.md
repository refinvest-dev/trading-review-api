# 운영 전환 순서

상태: **후보 순서. 시험용 DB에서만 리허설했고 운영 DB는 조사하거나 변경하지 않았다.** 기준일 2027-01-02.
이 문서는 Go migration, Core Auth 권한 SQL, 설정을 켜는 순서와 되돌리는 순서를 한곳에 모은다. 정책을 새로 정하지 않는다.
인계 조건은 [DB 인계](DATABASE_HANDOVER.md)와
[Context 운영 인계 순서](https://github.com/refinvest-dev/context/blob/e992366ea31dddbeaa0d587490fd0c59721ec6a3/docs/trading-review/deletion/TRADING_REVIEW_DELETION_HANDOFF_POLICY.md#운영-인계-순서)가 정본이다.

순서 원칙은 네 가지다.

1. Core와 Go가 동시에 Trading Review에 쓰지 않는다(ADR-072).
2. 추가하는 DDL은 먼저 넣고, 설정은 나중에 켠다. 되돌릴 때는 설정만 끄고 DDL은 남긴다.
3. Worker를 먼저 켜고, 그 Worker가 처리할 요청을 만드는 기능을 나중에 켠다.
4. 응답 필드를 받는 쪽인 Core를 먼저 배포하고 Go를 배포한다. 버전이 섞인 상태는 시작할 때 감지되지 않는다.

## 시작 전에 결정할 것

아래가 정해지지 않으면 운영에서 시작하지 않는다. 리허설은 "리허설에서 쓴 값"으로 대신했다.

| # | 결정 | 현재 상태 | 리허설에서 쓴 값 |
|---|---|---|---|
| D1 | Go SQL을 누가 어떤 도구로 적용하고 이력을 어디에 남기는가 | [두 대안](DATABASE_HANDOVER.md#migration-authority) 중 미선택. 적용한 Go 파일을 기록하는 표가 없다 | 표 소유자가 파일마다 Tx 하나로 직접 적용 |
| D2 | ID를 발급할 node 번호의 배정과 시작 값 | 표는 [platform 0001](../migrations/platform/0001_snowflake_nodes.sql)이 만든다. 행은 넣지 않는다. 번호 배정과 [기존 ID를 넘는 시작 값](../docs/adr/0002-durable-snowflake-allocation.md#저장-형태와-적용-gate)은 미정 | integration의 시험용 SQL과 node 두 개 |
| D3 | Import pin 표의 migration | **작성함.** [tradingrecord 0013](../migrations/tradingrecord/0013_import_pin_origins.sql) | integration의 시험용 SQL |
| D4 | 재처리 삭제 표의 migration | **작성함.** 후보 SQL을 [tradingrecord 0014](../migrations/tradingrecord/0014_reprocessing_deletion_inventory.sql)로 옮겼다. 표 정의는 그대로다 | 옮기기 전 후보 SQL |
| D5 | `trading_ledger_allocations`의 색인 두 개 | 삭제 Worker를 켜기 전에 필요하다는 [측정 결론](LEDGER_DELETION_SIZE_VERIFICATION.md#결정)에 따라 Core V24로 작성했다([core-api#230](https://github.com/refinvest-dev/core-api/pull/230)). 병합과 운영 표의 크기 확인, 적용 방법이 남았다 | 색인 없이 작은 자료로 실행 |
| D6 | 기존 회원과 새 회원을 `auth_member_access`에 등록하는 방법 | Core에 저장 기능은 있으나 호출하는 코드가 없다. 등록되지 않은 회원의 요청은 거절된다 | 시험용 회원을 SQL로 등록 |
| D7 | raw 파일 저장소와 키를 Go에 넘기는 방법 | [초안](https://github.com/refinvest-dev/context/blob/e992366ea31dddbeaa0d587490fd0c59721ec6a3/docs/trading-review/import/drafts/TRADING_REVIEW_RAW_STORAGE_SHARING_DRAFT.md)의 열린 질문 | Core와 Go가 다른 저장소를 사용 |
| D8 | raw 파일과 Session의 보관 기한 처리 | Core의 retention Worker를 끄면 대신할 Go Worker가 없다 | 처리하지 않음 |
| D9 | 운영 secret, 키, CA, 역할 비밀번호의 보관과 교체 | [Core 준비 항목 OQA-02](https://github.com/refinvest-dev/core-api/blob/f7721cbd7d575619fa1a208425b5f3c6cc858dae/engineering/OWNER_QUERY_ACTIVATION_READINESS.md) | 실행마다 만든 시험용 값 |

운영 DB의 실제 schema·Flyway 이력·역할과 backup/복구 가능 여부도 확인되지 않았다.
[인계 전 read-only 조사](DATABASE_HANDOVER.md#인계-전-read-only-조사)를 먼저 한다.

## DB 역할

Go 프로세스를 표 소유자나 superuser로 실행하지 않는다. 역할은 셋으로 나눈다.

| 역할 | 하는 일 | 가지지 않는 것 |
|---|---|---|
| 표 소유자(Core Flyway 역할) | Core migration, Go SQL, Auth SQL, GRANT | superuser일 필요 없음 |
| Go API 역할 | [api.sql](sql/runtime-roles/api.sql), [api-member-locks.sql](sql/runtime-roles/api-member-locks.sql) | DDL, 표 소유, `members`·`auth_*`·Compute 표 접근 |
| Go Worker 역할 | [worker.sql](sql/runtime-roles/worker.sql) | 위와 같고 회원 잠금 함수도 없음 |

- 표마다 필요한 명령만 준다. 행을 잠그기만 하는 표에는 한 열의 UPDATE만 준다(`SELECT … FOR UPDATE`에 UPDATE 권한이 필요하다).
- 회원 확인은 표 권한이 아니라 Auth schema의 `SECURITY DEFINER` 함수 11개의 실행 권한으로 한다.
- 없는 표가 있으면 GRANT가 실패한다. Go Main이 시작할 때 확인하는 표는 업로드와 업로드 복구에 쓰는 것뿐이므로 이 파일이 설치 확인을 겸한다.
- [check.sql](sql/runtime-roles/check.sql)은 읽기만 한다. 역할의 권한이 지나치면 위반마다 한 행을 반환하고, 통과하면 0행이다.
- 권한 파일은 Main의 모든 기능을 켠 경우의 합이다. 일부만 켤 때도 그대로 쓴다.

## 설치 순서

전부 표 소유자로 실행한다. 파일마다 `ON_ERROR_STOP`과 Tx 하나를 쓴다. Go 파일에는 `BEGIN`/`COMMIT`이 없다.
설치 자체는 업무 동작을 바꾸지 않지만 3-2부터 5까지는 Core의 Trading Review 쓰기를 멈춘 상태에서 한다.

| 단계 | 적용 | 이유와 확인 |
|---|---|---|
| 1 | Core 배포. Flyway V1~V24, 중계 설정은 모두 끔 | V22는 [별도 절차](https://github.com/refinvest-dev/core-api/blob/f7721cbd7d575619fa1a208425b5f3c6cc858dae/engineering/TRADING_EVIDENCE_RECORD_ROWS_ROLLOUT.md#deployment)를 따른다. V24는 색인을 만드는 동안 `trading_ledger_allocations` 쓰기를 막으므로 D5를 먼저 정한다. 기존 화면이 그대로 동작하는지 확인한다 |
| 2 | Auth `member-authority-candidate.sql`, 이어서 `member-authority-<기능>-candidate.sql` 11개 | 함수가 첫 파일의 표를 참조한다. 이미 옛 Auth 표가 있는 DB만 `*-permission-candidate.sql`로 열을 추가한다 |
| 3-1 | `migrations/tradingrecord` 0001, 0002 | |
| 3-2 | `migrations/tradingrecord` 0003 | 기존 Account마다 제어 행을 한 번 만든다. **이후 Core가 만든 Account에는 제어 행이 없다** |
| 3-3 | `migrations/tradingrecord` 0004~0011 | 0011의 함수를 다음 단계가 쓴다 |
| 3-4 | `migrations/analysis` 0001~0015 | 0003이 tradingrecord 0011을 요구한다 |
| 3-5 | `migrations/tradingrecord` 0012~0014 | 0012는 Analysis 표를 참조한다. 0013은 `trading_import_sessions`에 열·FK·색인을 더하는 동안 그 표를 잠근다. 0014는 0011의 함수를 요구한다 |
| 4 | `migrations/platform` 0001 | 다른 표에 의존하지 않는다. 권한 파일보다 먼저면 된다 |
| 5 | `api.sql`, `worker.sql`, `api-member-locks.sql`, `check.sql` | 앞 단계가 빠졌으면 여기서 실패한다 |
| 6 | node 행, Auth policy·caller·key 행, 회원 등록(D6) | node 행이 없으면 ID를 발급하지 않고 오류를 반환한다 |

`recover-parents.sql`은 이미 접수된 Go 삭제 요청이 있는 DB에만 쓴다. 새 설치에는 필요 없다.

순서를 어기거나 두 번 적용하면 SQL이 실패하고 Tx가 취소된다. 0011은 함수를 다시 정의하므로 두 번 적용해도 같은 상태다.
적용 이력 표가 없으므로(D1) 어디까지 적용했는지는 직접 기록한다.

## 켜는 순서

### 1. 읽기만 먼저

Core가 계속 쓰는 동안 켤 수 있다.

1. Go API를 `metadataEnabled`, `accountListEnabled`, `bookListEnabled`와 같은 조회 기능만 켜서 시작한다.
2. Core에 owner-query runtime 설정과 해당 중계(`trading-review.<기능>-proxy.enabled`)를 켠다.
3. 같은 자원을 중계 전후로 읽어 응답이 같은지 확인한다.

문제가 있으면 중계를 끄고 Core를 재기동한다. 쓰기가 없었으므로 정리할 자료가 없다.

### 2. 쓰기 전환 준비

1. Core의 신규 Trading Review 접수를 막는다.
2. Core가 접수한 삭제 요청과 정규화 실행을 Core에서 끝낸다.
   [인계 점검 도구](https://github.com/refinvest-dev/integration/blob/7e56491e744008860ce09cc9c4b4ee65278c782b/docs/trading-deletion-handoff-inventory.md)로 남은 요청을 확인하고
   [정규화 중지 절차](https://github.com/refinvest-dev/core-api/blob/f7721cbd7d575619fa1a208425b5f3c6cc858dae/operations/NORMALIZATION_CUTOVER.md#stop-and-inspect)를 따른다.
3. 모든 Core instance를 종료하고 DB 연결이 없는지 확인한다.
4. 0003 이후에 Core가 만든 Account의 제어 행을 채운다. 0003의 INSERT에 `ON CONFLICT (account_id) DO NOTHING`을 붙여 다시 실행한다.
5. 다음 Core 설정에서 Trading Review의 기존 Worker를 모두 끈다.

| Core 설정 | 값 | 멈추는 것 |
|---|---|---|
| `refinvest.trading-review.normalization.scheduler-enabled` | `false` | 정규화 접수·조회·결과·ACK |
| `refinvest.trading-review.normalization.delivery.spool-sweep-enabled` | `false` | 결과 임시 파일 정리 |
| `refinvest.trading-review.deletion-enabled` | `false` | 삭제 Worker |
| `refinvest.trading-review.retention-enabled` | `false` | 만료와 보관 기한 처리(D8) |
| `refinvest.trading-review.raw.*`의 root·keystore-path·keystore-password·key-alias | 설정하지 않음. 빈 값은 켜진 것으로 본다 | raw 고아 파일 Worker |

`refinvest.compute.enabled=false`는 Backtest도 멈추므로 정규화만 끄는 데 쓰지 않는다.

### 3. 쓰기 전환

중계 하나가 꺼져 있으면 그 기능은 Core의 기존 경로가 처리하고 DB에 쓴다. 따라서 **기존 쓰기 경로가 있는 기능의 중계는 한 번에 모두 켠다.**

| 순서 | 켜는 것 | 먼저 필요한 것 |
|---|---|---|
| 1 | Go Worker: `raw-upload-recovery`, `raw-artifact-deletion`, `import-session-deletion`, `book-deletion`, `account-deletion` | 설치 6까지, 색인(D5), 저장소(D7) |
| 2 | Go Worker: `normalization` | Core 정규화 scheduler 중지, Compute 연결, `normalizationArtifactGrantsEnabled` |
| 3 | Go API의 쓰기 기능: Account·Book 생성과 삭제, Import 생성·업로드·검증·재시도, 파일·Session 삭제 | 1과 2. `importRetryEnabled`는 `importValidateEnabled`를 요구한다 |
| 4 | Core의 해당 중계 전부와 caller 권한 | 3의 `readyz` |
| 5 | 장부 조회(`ledgerRevisionGetEnabled`, `ledgerRevisionListEnabled`)와 중계 | Core 배포 |

Go 설정은 기능 스위치(`…Enabled`)와 호출자 권한(`…Allowed`)이 따로이고, 꺼진 기능에 권한을 주면 시작을 거절한다.
중계를 켠 뒤 Account·Book·Import 하나씩을 실제로 만들고 지워 확인한 다음 접수를 연다.

### 4. 분석

기존 Core에 없는 기능이므로 쓰기 전환 뒤에 따로 켠다.

1. 정규화 결과 V2로 전환한다. V1 Revision은 분석할 수 없다. [전환 조건](../docs/design/normalization-worker/result-v2-supplement.md#켜기-전에-확인할-것)을 따른다.
2. `analysis` Worker와 `analysisInputGrantsEnabled`를 켠다.
3. `analysisReadEnabled`와 조회 중계를 켠다.
4. `analysisAdmissionEnabled`와 접수 중계를 마지막에 켠다. 이 설정은 `analysisReadEnabled`를 요구한다.

## 되돌리는 순서

| 시점 | 되돌리는 방법 | 남는 것 |
|---|---|---|
| 설치 중 실패 | 실패한 파일의 Tx는 취소된다. 원인을 고쳐 그 파일부터 다시 한다 | 앞서 적용한 표와 함수. 기존 Core는 이를 사용하지 않는다 |
| 설치 후, 켜기 전 | 할 일이 없다. Core를 계속 쓴다 | 위와 같음 |
| 읽기만 켠 상태 | 중계를 끄고 Core 재기동, Go 종료 | 위와 같음 |
| Go가 쓰기 시작한 뒤, 분석 전 | 아래 절차 | Go가 만든 업무 자료 |
| 분석을 켠 뒤 | 접수 중계만 끄고 앞으로 고친다. Core에는 분석을 읽거나 지우는 기능이 없다 | 분석 실행과 결과 |

Go가 쓰기 시작한 뒤에는 Core 중계만 끄면 안 된다. 다음을 순서대로 한다.

1. Core의 접수를 막는다.
2. Go 삭제 Worker와 정규화 Worker가 남은 요청을 끝낼 때까지 기다린다. **끝나지 않은 삭제나 정규화가 있으면 Core로 돌아가지 않고 Go를 고친다.**
3. Core를 멈추고 Go API와 Worker를 종료한다.
4. Go 역할을 `ALTER ROLE … NOLOGIN`으로 잠그고 남은 연결이 없는지 확인한다.
5. Core를 중계를 끈 설정으로 시작한다. Core의 기존 Worker 재기동은
   [별도 인수 검증](DATABASE_HANDOVER.md#실패-복구) 전에는 하지 않는다. 겹치는 Session이 발행됐다면
   [V22 이전 Core로도 돌아갈 수 없다](https://github.com/refinvest-dev/core-api/blob/f7721cbd7d575619fa1a208425b5f3c6cc858dae/engineering/TRADING_EVIDENCE_RECORD_ROWS_ROLLOUT.md#rollback).

추가한 표·열·함수, 삭제 표시(`trading_deleted_resources`), 멱등 기록, Flyway 이력은 지우지 않는다.

**다시 켤 때**는 쓰기 전환 준비부터 다시 한다. Core가 그동안 만든 Account에는 제어 행이 없어 Go가 그 Account에 쓰지 못한다.
준비 4의 INSERT가 이를 채운다.

## 새 migration의 설치 확인

2027-01-02에 platform 0001과 tradingrecord 0013·0014를 일회용 PostgreSQL 17에 설치했다. Core `V1`~`V23`과 Auth SQL 12개,
Go 파일 전부를 superuser가 아닌 소유자로 적용했다. 운영 DB에는 적용하지 않았다.

- 권한 파일 세 개가 모두 적용되고 `check.sql`은 두 역할 모두 0행이다.
- 세 파일은 두 번 적용하면 실패한다.
- 0013의 색인은 삭제할 때 쓴다. Session 50,000개에서 200개와 그 출처를 지우는 데 색인이 있으면 약 0.05초, 없으면 약 1.8초였다.

integration의 설치 코드도 이 파일들을 쓰도록 바꿨고([integration#115](https://github.com/refinvest-dev/integration/pull/115)), 같은 날 로컬에서 다시 실행한
리허설의 시나리오 38개가 모두 통과했다. Core V24는 이 설치와 리허설에 들어 있지 않다.

## 시험용 DB 리허설

[리허설 기록](https://github.com/refinvest-dev/integration/blob/8a03ba95f4d2593b1908b4ec47114031151f1aec/docs/activation-rehearsal-e2e.md)은 임시 schema에서 설치 1~6, 쓰기 전환, 분석, 되돌리기, 다시 켜기를 차례로 실행한 것이다. 확인한 것은 다음과 같다.

- superuser가 아닌 소유자 역할만으로 Core Flyway와 Go·Auth SQL 전부가 적용된다. 시작 전부터 있던 Account 세 개에 제어 행이 생긴다.
- `analysis/0003`을 0011 전에, 권한 파일을 표보다 먼저 실행하면 실패하고 schema가 바뀌지 않는다.
- 제한된 두 역할로 Import부터 분석 결과 조회까지, 만료된 업로드 후보의 정리, 그리고 Book과 Account 삭제 완료까지 끝난다.
- 중계를 끄면 Core가 Core와 Go가 만든 Account·Book을 모두 읽는다. Flyway 이력은 그대로다.
- Core만 쓰던 동안 만들어진 Account에는 제어 행이 없어 Go의 Book 생성이 503으로 실패하고, 행을 채우면 같은 요청이 성공한다.

문서의 순서와 다르게 했거나 하지 않은 것도 있다.

- 읽기만 켜는 단계와 Core의 접수를 막는 단계를 따로 실행하지 않았다. Core를 종료하는 것으로 대신했다.
- Go API를 먼저 켜고 삭제 Worker는 마지막에 켰다. 접수된 요청이 Worker를 기다린다는 것만 보여 준다.
- 끝나지 않은 Core 요청의 인계, 색인(D5), 저장소·키 인계(D7), 보관 기한(D8)은 다루지 않았다.
- Core의 raw 고아 파일 Worker는 끄지 않았다. Core 전용 저장소만 보고 있었다.
- 되돌린 뒤 Core의 기존 Worker를 켜지 않았다.
- 자료가 많은 표에서 DDL이 잠그는 시간을 재지 않았다.
