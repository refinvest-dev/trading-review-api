# E01/E02 로컬 환경·인계 조사 기록

상태: **로컬 관측 완료, 인계 준비 완료 아님**. [원시값을 제외한 증거](environment-handover-evidence.json),
[후속 절차/수용 계획](../docs/design/account-book-storage/environment-handover.md).
2026-11-09T16:16:57.326795+00:00 / 2026-11-09T16:16:57.813622+00:00에 서로 독립적인 READ ONLY/REPEATABLE READ transaction으로 조사하고 ROLLBACK했다.
두 DB는 하나의 공통 snapshot이 아니다. 최종 배포 대상의 DB identity/schema는 아직 확인되지 않았다.

## 범위와 실행 방법

Core `.env`와 integration `.env.local`의 로컬 연결 설정을 사용했다. Go `.env`에는 현재 DB 연결 값이 없다.
설정 파일·서비스를 변경하지 않았다. Python/psycopg standalone audit는 integration의 ignored 로컬 harness이며
Compute application import나 Core/Go/Compute 서비스 기동은 하지 않았다. 비밀값·DB명·접속주소·사용자/role명·
개별 사용자 ID/이름/원본 행·업무 key/token/payload hash/locator는 커밋하지 않는다. timezone은 fixture의 집계만 기록했다.

```sql
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL statement_timeout = '8s';
SET LOCAL lock_timeout = '1s';
-- pg_class/namespace, information_schema.columns, pg_constraint,
-- pg_indexes, pg_trigger와 허용한 status/count(*) 집계만 조회.
SELECT current_setting('transaction_read_only'), current_setting('transaction_isolation');
ROLLBACK;
```

접속 timeout 5s·idle-in-transaction 15s, default_transaction_read_only=on도 사용했다.
SELECT 실패 시 안전한 오류 분류만 보고하며 자동 쓰기/다른 DB fallback은 하지 않는다.
실행 명령은 integration 로컬 `python -B .integration-data/trading-review-design/account_book_handover_work.py db`와
`... source`다. 로컬 harness는 배포 도구/CI에 편입하지 않았으며 재검증 시 같은 제한과 고정 source를 사용한다.

## 관측한 환경

| 항목 | 로컬 Core 설정 후보 | 로컬 integration public |
|---|---|---|
| PostgreSQL / replica | 16.4 / false | 16.4 / false |
| effective schema | public | public |
| 전체 schema의 TR table | 0 | public 41개 + 별도 test schema 존재 |
| public Flyway history | 없음 | 없음 |
| public filename-only 장부 | 없음 | V1~V10, 10개 |
| configured role superuser | true | true |
| allocator relation | 없음 | 없음 |

Core 후보 public에는 members가 있었지만 DB 전체의 빈 상태를 증명하지 않는다. 실제 legacy DB가 다른 곳에
있을 가능성을 해소하지 않은 채 신규 설치/upgrade·baseline을 선택하지 않는다. 현재 두 role의 권한은
최소 권한 Go runtime 검증 결과가 아니다. Go DB 연결/권한도 아직 검증하지 않았다.

## 소유권과 schema 차이

Core 6a4f11ca1228a803c9b1eccf334eaa2220ee3551의 source 전역 migration은 21개, TR은 15개(V1~V10/V13~V17)다.
exact Git byte SHA-256을 기록했으며 Flyway checksum을 계산/인정한 것이 아니다.
Core TR 생성 table은 32개이고 integration public에는 24개가 있다. 다음 8개가 없다.

- `trading_deletion_checkpoints`
- `trading_deletion_copy_tasks`
- `trading_deletion_dispatch_tasks`
- `trading_deletion_object_tasks`
- `trading_deletion_revision_tasks`
- `trading_deletion_runtime_tasks`
- `trading_deletion_session_tasks`
- `trading_deletion_worksets`

이는 V13/V14 생성 table 부재이며 V15~V17 등의 column/제약 적용도 별도 대조해야 한다.
장부 V1~V10과 table 부재가 전체 catalog 일치·각 SQL 성공을 증명하지 않는다. 자동 apply/repair하지 않았다.
integration initializer의 SQL 적용과 장부 INSERT는 별도 transaction이므로 중간 실패 가능성을 구분한다.

동일 public에는 Compute migration 소유 TR table 17개가 있다. Compute source의 20개 중 normalization
runtime deletion/execution 3개는 이 public에서 없다. 이 차이를 Go migration으로 고치지 않는다.
Core/Go 지원 table과 Compute job/attempt/terminal/ACK receipt는 접두사로 구분할 수 없어 source 목록을 대조했다.
TR→members FK 4개는 NO ACTION/validated였고, 관측한 TR user trigger는 12개였다. function 구현/권한까지
전체 일치한다고 주장하지 않는다. Member 삭제·Core authority 연계도 미검증이다.

## integration fixture 상태 집계

| 대상 | 관측 |
|---|---|
| Account/Book | ACTIVE 68 / ACTIVE 84 |
| ImportSession | ACCEPTED 41 / PROCESSING_FAILED 54 / REJECTED 16 |
| Run/Dispatch | 각각 PUBLISHED 41 / TERMINAL_FAILURE 70 |
| ACK | ACKNOWLEDGED 38 / TERMINAL_FAILURE 3 |
| staging / DeletionRequest | 0 / 0 |
| Dispatch/ACK lease_expires_at | nonnull 0 / 0 |
| idempotency | 596, resource_id NULL 0 |
| normalization transition | paused=false 1행 |

Name 길이 범위·nonpositive ID·negative version/generation·역전 metadata·Book parent/owner/venue 이상은
이번 집계에서 0이었다. 모든 이름이 ASCII, timezone은 Book 84개 모두 UTC였다. 새 Unicode/alias/DST·Snowflake
형식/legacy 발급 고수위·DB/HTTP 왕복을 증명하는 표본은 아니다. ID 값/최댓값·개별 작업은 추출하지 않았다.

각 DB의 다른 client session은 관측 순간 0이었다. 이 수치와 lease 0·Run terminal은 배포 writer가 비활성화됐다는
증거가 아니다. ACK 실패 3건을 수정·재전송·삭제하지 않았고, 실제 Compute TTL/ACK receipt/외부 부재도 확인하지 않았다.

## Core 중단 source 검토

Core source에서 dispatch/poll/result/ACK/staging Scheduler는 refinvest.compute.enabled로 등록되지만
deletion-enabled/retention-enabled는 matchIfMissing=true다. result spool sweeper에는 별도 조건이 없다.
normalization paused/advisory gate는 해당 경로만 제어한다. 전체 TR 접수/retention/purge/직접 호출·spool과
Core 중계 재시작의 비활성화를 입증하는 단일 switch가 구현됐다고 하지 않는다. 실제 배포 설정/프로세스는 변경하지 않았다.

## 검증 상태와 다음 단계

실행: 로컬 두 DB read-only catalog/집계, 고정 source 21개 migration/Compute table 소유권 대조,
문서·JSON·OpenAPI/사용자 파일 보존 검사. CI 결과는 PR Evidence에 별도 기록한다.
미실행: 확정 deployment target 감사·migration/baseline/DDL/seed·role 변경·backup/restore·Object/DEK/Compute
접근·Core 중단/재기동·새 HTTP/driver 경합·부하·E2E 및 새 E01/E02 수용 계획 10개.

다음은 실제 대상 DB/schema 확인, 설치/upgrade 경로와 authority 채택, Core 중계 재시작의 TR writer 배제,
실제 작업/키·backup/복구 증거다. 문서 PR merge/CI는 migration 적용·runtime 활성화·업무 구현 전환이 아니다.

## 직전 snapshot 전파의 실패와 복구 범위

Context #56 merge revision `12e9387e4d99f074c62a92fa2a07031a4534fe25`의 [자동 전파](https://github.com/refinvest-dev/integration/actions/runs/42652098715)는 candidate-sync에서 실패했고 smoke는 skipped였다.
새 제품 문서의 GitHub .md permalink를 Analytics 검사기가 로컬 파일로 해석한 오류이며 실제 계약 불일치가 관측된 것은 아니다.
Context 측 검사기 수정·회귀 테스트 3개·Analytics PR CI와 checker 수정 merge 후 자동 재전파 경로를 별도 PR로 준비한다.
로컬 원본 checker 실패를 재현했고 수정 후 Analytics 전체 검사/로컬 링크 190개·회귀 3개·impact workflow 테스트 2개를 통과했다.
이는 실패한 기존 run의 성공 전환이나 새 candidate smoke 완료를 뜻하지 않는다. 사람이 Context 수정 PR을 merge한 뒤
그 새 전체 Context SHA로 자동 전파·collector와 Core #122의 최신 head/base/evidence를 확인한다. 오래된 실패 run을 같은 핀으로 재실행해 고쳤다고 하지 않는다.

## Context #57 merge 이후 전파·준비 상태

Context #57은 `8351e18e83c981d0199d14c74b165233ce82bd21`, Go #32는 `58d3eff9f5d7680c0893578dbc17c582700d9250`로 merge됐다.
[새 자동 전파](https://github.com/refinvest-dev/integration/actions/runs/42660049897)의 propagate/contract/smoke는 성공했지만 두 artifact 모두 Context worktree=dirty였다.
[완료 collector](https://github.com/refinvest-dev/integration/actions/runs/42661297980)는 freshness=current/outcome=failure를 기록했다.
SHA는 manifest와 일치했으며 Core #122 head `b685a2e33ea3149aeb6b3e4a4b42b7b65f27dd49`도 일치했다. workflow 성공을 collector 성공으로 바꾸지 않는다.

integration의 Analytics 호출 한 곳에 -B가 없어 helper import가 bytecode를 쓰는 동작을 실제 PowerShell block으로
격리 재현했다. 수정 전 성공/실패 두 경로 모두 파일 manifest가 달라졌고 수정 후 두 경로가 무변경·실패 전파를 통과했다.
[integration 수정 PR](https://github.com/refinvest-dev/integration/pull/57)은 이 호출과 회귀 2개만 바꾼다. ignore 추가/collector의 clean 기준 완화는 하지 않는다.
추가 evidence 테스트 28개·workflow 테스트 3개도 통과했다. 로컬 publisher 검사는 90초 timeout으로 미완료다.

로컬 Context main과 Core main의 preflight는 draft/문서 snapshot 미반영으로 실패해 E2E를 시작하지 않았다.
이것은 새 candidate 검사와 별개다. 기존 DB 관측은 앞 절의 시점 그대로이며 이번에 DB/설정을 다시 조사하거나 변경하지 않았다.

수정 integration SHA `767ce47ae75f8c5abbd053785e22a534f4f08cbe`를 고정한
[계약 검사](https://github.com/refinvest-dev/integration/actions/runs/42665501034)와 [기존 Core/Compute/Web smoke](https://github.com/refinvest-dev/integration/actions/runs/42665938519)는 성공했다.
두 compatibility artifact에서 동일한 다섯 checkout SHA·모든 worktree=clean·verification/validation success를 확인했다.
이는 feature branch를 고정한 독립 검사이며 기존 main propagation/collector 결과를 덮어쓰지 않는다.
trading-schema-regression은 선택 job으로 skipped였고 Go SHA/업무 E2E도 이 다섯 checkout의 검증 대상이 아니다.

기본 sibling-main [Contract sync](https://github.com/refinvest-dev/integration/actions/runs/42665355409/attempts/1)와
[API smoke](https://github.com/refinvest-dev/integration/actions/runs/42665355433/attempts/1)는 Core snapshot 미반영으로 실패했다.
로그에서 snapshot 불일치를 확인했으며 고정 후보 green을 main green으로 표시하지 않는다.
Linux Contract CI의 Test propagation policy and evidence binding step은 publisher 명령을 포함해 성공했다.
로컬 publisher timeout은 별도 미완료 기록으로 유지한다.

위 절은 복구 전 시점의 기록이다. 기본 PR 검사에는 Core main snapshot 반영이 먼저 필요하므로,
반영 순서는 아래 최신 복구 기록으로 바로잡는다. 실제 target DB는 여전히 미확정이다.
DB 인계 준비와 독립 설계 작업을 분리해 다음은 ImportSession/Artifact/NormalizationRun Domain 카드 검토로 이어갈 수 있다.


## main CI 복구 완료

검증 시점: 2026-11-10T03:10:45.437745+00:00. Core #122가 먼저 반영된 뒤 integration #57의 기본 PR 검사가 재실행돼 성공했고,
integration #57도 반영됐다. 올바른 기본 검사 복구 순서는 **Core snapshot 반영 → integration PR CI 재실행 →
integration 수정 반영 → 새 main 전파/collector 확인**이다. 이전 integration 우선 안내를 정정한다.

| 검증 | 실제 main 결과 |
|---|---|
| 기본 Contract sync | [success](https://github.com/refinvest-dev/integration/actions/runs/42744412754) |
| 기본 Core→Compute/Web smoke | [success](https://github.com/refinvest-dev/integration/actions/runs/42744412535) |
| 최신 main/Context 고정 전파 | [success](https://github.com/refinvest-dev/integration/actions/runs/42746464051) |
| 완료 collector | [success/current](https://github.com/refinvest-dev/integration/actions/runs/42747269328) |
| artifact | 위 기본 검사 2개와 전파 검사 2개의 compatibility JSON에서 동일한 다섯 SHA·모든 worktree clean |
| 로컬 계약/문서 | verify-contract-sync.ps1 -IncludeWeb 성공, Core verify-context-doc-sync.ps1 성공(34 files) |

이번 main 조합은 Context `8351e18e83c981d0199d14c74b165233ce82bd21`, Core `8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, Web `9354dfe321ee8543c10e0914249f06d6643ca6db`,
integration `05980836db117bb3ec26e236698956e20a91ca07`다. 정본 snapshot이 이미 반영돼 새 snapshot PR 유무는 JSON 증거의 snapshotPRs로 확인한다.
이 성공은 옛 collector failure를 변경한 결과가 아니라 새 main 조합으로 검증한 결과다.
선택적인 trading-schema-regression job은 skipped였고 Go 서비스 SHA/업무 E2E는 기존 다섯 checkout 검증 범위에 포함되지 않는다.

로컬 preflight는 서비스 기동·사용자 DB 변경 없이 수행했으며 기존 환경 파일/사용자 변경을 보존했다.
원래 DB 관측·실제 target 미확정·migration authority/권한·키/Object·복구·제품/기술 수용 계획의 미검증 상태는 유지한다.
계약 동기화 실패를 이유로 독립 설계를 중단할 필요는 해소됐고 다음 작업은 ImportSession/Artifact/NormalizationRun Domain 카드다.
