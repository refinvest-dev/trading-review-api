# Workflow candidate SQL·제약·전체 writer·수용 연결

상태: [상세 계약](README.md)의 **실행하지 않은 SQL/물리 후보**. `candidate_*`·`:parameter`는 설명용 이름/바인딩이며 실제 DDL/API가 아니다.
PostgreSQL 17 문서는 SQL 동작의 참고 근거다. 이번에 DB 버전/설정·migration/history를 변경하거나 SQL/EXPLAIN을 실행하지 않았다.

## request fence와 뒤 statement

```sql
INSERT INTO candidate_public_request_fence(owner_id, operation_id, request_key)
VALUES (:owner_id, :operation_id, :request_key)
ON CONFLICT (owner_id, operation_id, request_key) DO NOTHING;

SELECT owner_id, operation_id, request_key, decision_ref
FROM candidate_public_request_fence
WHERE owner_id=:owner_id AND operation_id=:operation_id AND request_key=:request_key
FOR UPDATE;
```

물리 fence와 request receipt를 분리할지는 후속 소비자/이력 검증 대상이다. key 보관/보호 표현도 기존 namespace/정책을 유지한다.
위 단계는 직렬화만 하고 current Guard 뒤 semantic 비교·admission/decision 저장을 같은 Tx에서 이어간다.
READ COMMITTED에서 DO NOTHING의 충돌 row가 같은 INSERT snapshot에는 보이지 않을 수 있으므로 같은 CTE의 fallback SELECT만 믿지 않는다.
다음 statement에서 잠긴 원 row를 확인하고 NULL/unresolved decision을 정상 Replay/ID=0으로 읽지 않는다.
근거: [PostgreSQL transaction isolation](https://www.postgresql.org/docs/17/transaction-iso.html).
예상 중복 외 unique/부분 DML 오류로 실패한 Tx에서 SELECT를 계속해 Existing으로 처리하지 않는다. callback error로 rollback한 뒤 새 bound Tx/원 fence로 복구한다.

암호화된 재처리 receipt의 구체 우선안은 [전용 SQL/잠금](../workflow-receipt-storage/sql-and-lock-plan.md)이다.
위 평문 INSERT fence는 일반 경계 예시이며 새 보호 key의 DDL/runtime 확정이 아니다. 전용안은 profile SHARE·빈 key advisory fence·slot/lookup을 같은 namespace 의미로 연결한다.

## queue-only claim과 current CAS

```sql
-- 삭제 실행 carrier 예시. 재처리/child는 각 허용 phase의 별도 predicate를 정의한다.
SELECT q.id
FROM candidate_deletion_execution q
WHERE q.state NOT IN ('COMPLETED','FAILED')
  AND q.next_due_at <= :candidate_time
  AND (q.lease_until IS NULL OR q.lease_until <= :candidate_time)
ORDER BY q.next_due_at, q.id
LIMIT :bounded_limit
FOR UPDATE OF q SKIP LOCKED;
```

같은 짧은 Tx에서 lock 뒤 fresh 시각으로 eligibility/lease를 재검사하고 새 nonce/epoch·finite lease를 저장한다.
candidate_time은 후보 검색용이지 완료 권위 시각이 아니다. parent/외부 I/O를 추가하지 않고 commit한 뒤 새 parent-first Tx로 진입한다.
SKIP LOCKED는 불일치 view를 만들 수 있으므로 정확 일반 조회/count가 아닌 queue 경쟁 회피에만 쓴다. 모든 종류의 대기가 없어지는 것도 아니다.
근거: [PostgreSQL SELECT locking](https://www.postgresql.org/docs/17/sql-select.html).

```sql
-- 필요한 parent/control·실행 row를 graph 순서로 잠그고 검증한 뒤의 checkpoint CAS 단편.
UPDATE candidate_deletion_execution
SET row_version=row_version+1, next_due_at=:next_due_at
WHERE id=:execution_id AND request_id=:request_id
  AND claim_epoch=:claim_epoch AND lease_nonce=:lease_nonce
  AND row_version=:loaded_current_version AND lease_until>:post_lock_time
  AND phase=:expected_phase
RETURNING row_version;
```

이 한 문장이 전체 business 권위를 대신하지 않는다. 같은 Tx에서 원 scope/generation·plan/item/effect·모듈 proof와 Root 전이를 함께 검증/저장한다.
추가 저장/CAS가 실패하면 전부 rollback한다. 0건을 false 정상 receipt로 반환해 이전 evidence만 commit하지 않는다.
parent/child/Root version과 execution row version을 구분한다. renewal 후 current version을 reload하더라도 원 epoch/nonce/intent를 반드시 확인한다.
같은 claim의 승인 phase 진전은 원 operation ref에 결속하고 Release가 send fence/UNKNOWN·누적 예산을 초기화하지 못하게 한다.

## 논리 저장 구조와 제약 후보

| 영역 | 필요한 제약/검증 | 피할 가정 |
|---|---|---|
| public mapping/decision | 기존 namespace unique·typed resource/outcome·원 의미/profile·완성 ref 관계 | NULL=0/Replay·별도 예약 commit·payload를 무조건 upsert |
| 삭제 원본/remediation | 원 logical owner/scope-generation과 원본/직접 successor·chain/retention 구분 | 모든 request에 같은 unique를 적용해 remediation 금지·기존 V14를 정본과 동일시 |
| count/checklist/closure | 원 snapshot origin/정의 pin·nonnegative/NOT NULL·원 범위/ref·보완 page identity/fingerprint | legacy 0의 snapshot 승격·captured=true만으로 완전성 주장 |
| request execution/증거 | 소유 request/phase의 유효 carrier·nonce/epoch/version·item/plan/incarnation의 중복/참조 | 모든 claim을 한 공용 queue로 합침·다른 lease의 proof 기록 |
| reprocessing logical/attempt | 원 canonical key·하나의 active/성공 의미·exact full binding·explicit retry successor | outputs/publish 추가 hash·단일 Run upsert·UNKNOWN 해소 전 새 child |
| child intent/input | parent 업무 attempt/역할 unique·원 목적/ID·완전 입력 pair·version/hash/소유권 관계 | accepted Session 재개·ordinary active unique 제거·반쪽 bind |
| stage/prepared source | immutable incarnation·batch identity/content·seal/verify ref·stable private/public ID/FK | flag만 검증·private R2 조기 공개·ID 재매핑으로 FK 충족 |
| final decision/Outbox | requested children/source/target/lineage·logical success·모듈별 ACK decision binding의 원자 참조 | live delivery row나 현재 pointer만으로 과거 성공 판정 |
| control/resource | 보존 carrier/parent·원 scope/coverage·reservation/incarnation·새 adoption/late write fence | root FK cascade로 복구 자료 삭제·다른 owner hash dedup |

기본 column CHECK는 현재 row의 구조/값을 검증한다. 여러 모듈의 closure·count·전 child 공개·현재 Guard를 CHECK 함수 하나로 증명하지 않는다.
필수 NULL 방지는 별도로 표현하고 cross-row 관계는 FK/unique·원자 application 검증 등 적합한 수단으로 나눈다.
근거: [PostgreSQL constraints](https://www.postgresql.org/docs/17/ddl-constraints.html).
물리 FK/deferral·대량 materialization/삭제 cascade가 최종 짧은 Tx·복구/retention과 양립하는지 검증해야 한다.
Core Member 등 비TR table의 FK/cascade는 Go 삭제 control/actual proof를 대체하지 않으며 인계·서비스 경계를 별도로 검토한다.
신규 Snowflake와 legacy UUID/opaque ID·source/ACK scalar·hash·JSON/NULL/정확 금액·시각/원 receipt는 보존한다. 자동 baseline/repair·이력 없는 migration 재실행은 없다.

## 공통 상대 순서와 전체 writer

```text
receipt 기술 profile SHARE (해당 mutation)
 -> namespace를 변경하는 public command / receipt 전환·해제의 key 예약 fence
 -> carrier 집합 -> Account -> Book -> 필요한 Session/Artifact -> 기존 NormalizationRun
 -> current Guard/semantic 비교 -> typed logical fences(안정 순서)
 -> ReprocessingRun 집합 -> AnalysisRun -> execution Dispatch
 -> DeletionRequest/control -> closure/workset/item -> Stage/ACK/resource guard
```

receipt 전환/해제도 key-first 순서다. parent/control을 잡은 계획 Tx 안에서 namespace 잠금을 나중에 추가하지 않는다.
queue-only claim/계획 commit 뒤 새 Tx로 재진입하며, 여러 key면 bounded 안정 순서와 실제 물리 row/FK/trigger를 검증한다.
상세는 [예약 전환](../workflow-receipt-storage/transactions-and-retirement.md)·[키 해제](../workflow-receipt-storage/restore-and-key-release.md)를 따른다.

이는 기존 단계별 graph를 합친 후보이며 모든 경로가 모든 row를 잠그지는 않는다. queue-only claim은 별도 commit 후 위 graph로 재진입한다.
request/execution이 같은 물리 row이면 logical 별칭만 다르게 붙여 순서를 입증하지 않는다. 그 실제 잠금 시점/재진입과 FK/trigger를 검증한다.
필요 row 집합이 달라져 앞 rank를 추가해야 하면 현재 Tx를 끝내고 올바른 순서로 재계획한다. published immutable Revision을 편집 Root처럼 취급하지 않는다.

| writer 집합 | 반드시 대조할 영향 |
|---|---|
| Account/Book/Import·retention/TTL | membership/count·source Guard·carrier/빈 Session 관계 |
| 일반 Normalization/Analysis·child 접수/BindOnce/grant/claim 후 실행 | 원 scope/parent/논리 fence·원 remote effect·private 목적 |
| 일반/복합 공개·latest/lineage·cancel/failure | 논리 success·두 모듈 receipt/Outbox·현재 pair/정책·미해결 send fence |
| purge/sweeper·late identity·remediation·shared adoption | control carrier/coverage·삭제 예약·참조/보존 자료·request별 claim |
| Member cascade/운영 이관/restore | 다중 carrier 집합·권위 상태·quarantine·원 receipt/key/legacy 역사 |

한 writer 미참여만으로 count/접근 차단의 전제가 깨질 수 있다. `FOR UPDATE OF a,b` 표기나 함수 호출 순서가 실제 전역 선점 순서를 보장하지 않는다.
PK/FK key-share·unique/ON CONFLICT·trigger/cascade·부분 index predicate·다중 scope를 포함해 실제 SQL/경합으로 확인한다.
index 존재는 planner 사용/성능의 증거가 아니다. 실제 parameter/prepared query가 partial predicate를 입증하는지와 plan/행/버퍼·잠금/메모리를 검증한다.
unique enforcement와 index scan 선택도 다르다. 근거: [PostgreSQL partial indexes](https://www.postgresql.org/docs/17/indexes-partial.html).

## WFP-R01~10 — 고정 source 대조

| ID | source | 처리/한계 |
|---|---|---|
| WFP-R01 | [Core idempotency](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingIdempotencyStoreAdapter.kt) | Insert/다음 locked SELECT·NULL resource·semantic 비교 위치를 분리. getLong만으로 미완성 ID 의미를 확정하지 않음 |
| WFP-R02 | [Core inventory](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcDeletionScopeInventory.kt) | Analysis/Reprocessing 기본 0·Session FK와 목표 전 모듈/provenance/private closure의 차이 |
| WFP-R03 | [WorkStore](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingDeletionWorkStore.kt)·[Execution](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcDeletionRequestExecution.kt) | claim capture·lease/version·checkpoint commit 참고. 새 queue-only/전체 graph·late control 지원 완료 아님 |
| WFP-R04 | [V14](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V14__trading_deletion_execution_leases.sql)·[V17](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V17__trading_deletion_count_snapshot.sql) | 원본 partial unique/remediation successor·LEGACY_PARTIAL을 새 정본/0 backfill로 해석하지 않음 |
| WFP-R05 | [V3](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql) | ordinary Session unique·result pair/불변 FK와 child/private stable namespace 분리 |
| WFP-R06 | [Analytics Reader](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt)·[Builder](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt) | published V2/UUID·분리 read/Storage I/O를 prepared source/Tx 밖 export로 그대로 대체 가능하다고 하지 않음 |
| WFP-R07 | [Normalization DTO](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/api/schemas/trading_review_jobs.py)·[Analytics DTO](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/api/schemas/trading_analytics_jobs.py) | strict 기존 body/두 입력·Finding disabled. 새 child purpose/실행 surface 지원 gate |
| WFP-R08 | [Analytics jobs](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py)·[Normalization 삭제](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/normalization_deletion.py) | effect/current·유한 ACK/receipt·feature별 actual absence를 구분. 새로운 Analytics 부재 증거 없음 |
| WFP-R09 | [Go Runner](https://github.com/refinvest-dev/trading-review-api/blob/aa1199e97fd7d03ee97fa32017afe1163515d431/internal/platform/database/runner.go)·[ADR-0001](../../adr/0001-transaction-bound-capabilities.md) | 현재 Scope Exec/Scan·수명과 business binding 구분. bounded rows/Close 능력 부족을 pool 우회로 해결하지 않음 |
| WFP-R10 | [Context WP/수용](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_ACCEPTANCE_DRAFT.md)·[ADR-073](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md) | typed outcome/receipt·새 custody/창은 정책 채택 별도. literal schema/hash·수치/실제 consumer/운영 증거 필요 |

## 기존 수용 계획 연결 — 모두 미실행

| Port/경계 | 기존 계획에서 확인할 assertion |
|---|---|
| P01~05 | TR-ACC-DELETE-001~008/011·T02-C01~05/T03-O01~05·DCTRL-R01~04: Guard 뒤 replay·원 count/closure·동시 writer·원자 접수·legacy NULL |
| P06~09 | DELETE-009~014·DCTRL-R05~10·AST-A10/A22/A23·APC-A06/A07/A13: stale claim/late effect·부분 증거·coverage/정리/새 remediation·restore |
| P10~12 | TR-ACC-REPROCESS-002/007~009·WR-DRAFT-03~09: 원 response-kind/failed audit·commit 뒤 business 오류·단일 successor·UNKNOWN 복구 |
| P13~16 | REPROCESS-001/003~006·WR-DRAFT-01/02/10~12·APC-A05/A10/A11: ordinary 불변·지원 surface·stable private ID/입력·completed child lease 해제 |
| P17/18 | REPROCESS-009~011·WR-DRAFT-13/14·AST-A13~15/APC-A11: Record 성공 뒤 Analysis/ACK 실패·known abort/UNKNOWN·cancel/delete·나중 latest 변경 |
| P19/SQL | DELETE-012~014·RACK-DRAFT-01~12·AWR-A22~28/APC-A12~16: 고정 ACK decision/delivery·actual absence·constraint/plan/heap·인계/backup |

정확 Then/기술 ID는 [Workflow 기존 연결](../workflow/review-and-acceptance.md)·[삭제 연결](../workflow-deletion-storage/review-and-acceptance.md)·
[재처리 연결](../workflow-reprocessing-storage/review-and-acceptance.md)·[APC 계획](../analysis-persistence/sql-locks-and-acceptance.md)과 Context 정본을 따른다.
새 semantic 테스트 namespace는 추가하지 않는다. SQL/DDL/EXPLAIN·동시성·UNKNOWN 장애·새 업무 HTTP/Worker/E2E·운영 인계는 미실행이다.
