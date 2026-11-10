# SQL·전체 잠금 순서·제약·수용 계획

상태: [상세 계약 후보](README.md). source migration/SQL을 읽은 기록이며 실제 catalog/history·EXPLAIN·DDL/DML 실행 결과가 아니다.
기존 공유 PostgreSQL의 TR만 인계하며 다른 Core/Compute 테이블을 변경하지 않는다. Core TR writer는 중단하고 Go만 쓴다.

## 권장 잠금 계획과 예외 경로

| 경로 | 우선 후보 순서 / 검증할 조건 |
|---|---|
| public command/control | service/위임 검증·읽기 preflight → public request namespace fence → 검증된 Root-independent Account control carrier → Account→Book→Session→Artifact 안정 ID→Run→Dispatch→Stage/후속 row |
| 멱등 완료 | 이미 보유한 같은 claim row의 Complete. parent를 잡은 뒤 새로운 public key fence를 얻지 않음 |
| Worker 업무 저장 | queue claim commit → 새 carrier/parent-first Tx → 필요한 Run/Dispatch/Stage/ACK. public request fence를 역으로 얻지 않음 |
| queue/ACK-only claim | 대상 queue row만 SKIP LOCKED·commit. 그 Tx에서 parent를 기다리지 않음 |
| grant 발급/consume | 현재 parent/source/Run/Dispatch와 grant row의 순서를 삭제 경로와 통일. stream/Object I/O는 commit 뒤 |
| Artifact-only purge finish | 자기 row/version/claim·fresh clock만 사용하면 parent 역대기 없음. caller가 다른 잠금을 추가하면 전체 graph 재검증 |
| 삭제/control/remediation | scope Guard·closure/count/checklist·Analysis/재처리 참여, control key/claim을 포함해 위 규칙과 일치 |
| DBA transition/reconcile | 별도 pause/epoch·send drain·evidence 권한. 일반 command lock graph와 동시에 실행 가능한지 확인 |

[통합 IT-T01](../importing-decisions.md#it-t01--공통-잠금-우선안-정합화)에 따라 request fence-first는 **public key가 필요한 command의 기술 우선안**이다.
AcquireFence의 직렬화와 Guard 뒤 CompareClaim의 payload/replay 판정을 구분한다. carrier의 저장/수명은 T02 증적 대기이며 Root 소멸 뒤 생략하지 않는다. 인증/권한 선행 조건을 우회하거나 namespace row 자체를 권한으로 쓰지 않는다.
같은 key/다른 parent 요청의 fingerprint와 저장된 참조를 판별하고 현재 owner/Guard를 잠금 아래 다시 검증한다.
namespace-first와 parent-first를 같은 writer 집합에 임의 혼용하면 안 된다. 기존 scope 순서의 Account→Book→Session…와
public key의 상대 순서를 함께 명시한 것이며, source 전체가 이미 이 순서를 지킨다고 주장하지 않는다.
다중 scope 작업은 Account/Book 등 같은 계층에서 안정 ID 순서를 정하고 FK·trigger·ON CONFLICT의 암묵 잠금까지 포함한다.
전체 graph를 입증하기 전에는 각 SQL의 `FOR UPDATE OF a,b,s` 표기만으로 실제 acquisition order를 보장한다고 하지 않는다.

Core GrantIssue/Consume는 INSERT SELECT/UPDATE FROM에서 현재 parent 조건을 검사한다. 같은 statement라는 사실만으로
삭제 writer와 동일 parent row lock/선형화가 완성되는 것은 아니다. caller·FK lock·grant revoke/삭제 조건까지 실제 경합으로 검증한다.
retention finish의 materialized row lock 뒤 clock_timestamp와 queue의 caller now 비교도 같은 시각 규칙으로 추정하지 않는다.

## source의 물리 제약과 Query Plan 검토

| source | 확인한 제약/index | 확인해야 할 실제 계획/보장 |
|---|---|---|
| V2 | Session `(book, created_at DESC,id DESC)`·owner index, Artifact `(session,role)` unique | bounded list/total·empty page·role slot 경쟁. owner FK가 현재 삭제 권한을 대신하지 않음 |
| V3 | active Session Run partial unique, attempt token unique·(run,number) PK | exact head/predecessor/CAS·새 Run/attempt 삽입과 중복 admission |
| V3/V5 | compute_key unique, active dispatch partial unique, status/due/lease index·result/poll counters | predicate 상태 범위 검토. V3 dispatch partial unique는 PENDING/SUBMITTED이며 RESULT_READY 전체 불변식 증명 아님 |
| V5 | stage Run PK·item(run,section,identity) PK, ACK key·(run,payload,disposition) unique·due index | stage idempotency/full descriptor·ACK 충돌 binding, lease/due 정렬의 scan/lock 범위 |
| V7 | UTF-16 sort-key C collation index `(run,section,sort_key)` | bounded section visit·nullable legacy sort-key 보정·동일 정렬 tie/정본 identity 검증 |
| V8 | V2 supplement unit FK/JSON 저장 | 논리 allocation/evidence 1:1 관계·zero/NULL 보존, FK만으로 semantic integrity 충분하지 않음 |
| V9 | 결과 쌍을 포함한 Revision logical unique·Run/Dispatch pair FK·immutable trigger | 기존 V1 backfill 이력·exact pair·source/hash/key 불변. 최신 file만 보고 재실행 금지 |
| V10/V13~V17 | create fence/epoch·삭제 task/lease·retention retry/clock·count snapshot | source 운영 프로토콜·history/적용 상태, 원 authority/count/checkpoint 보존 |

추가 index는 실제 query의 WHERE/ORDER·row 수/분포·selectivity·읽기/쓰기 비용·삭제 범위/lock 경합을 측정한 뒤 결정한다.
단순히 index 이름이 존재한다고 index scan·짧은 Tx·bounded DB memory를 주장하지 않는다. 이번에 EXPLAIN ANALYZE를 실행하지 않았다.
실제 검증은 격리 integration DB에서 representative fixture와 plan/rows/buffers·wait/deadlock·latency를 수집한다.
사용자 개발/운영 DB에 test DDL·backfill·자동 baseline/repair를 실행하지 않는다.

## 이번 상세화에서 구분한 source 차이

| ID | 항목 | 판단/후속 조건 |
|---|---|---|
| IPC-R01 | command bool/affected rows | 존재 bool과 저장 상태/receipt 분리, 부분 DML 오류 전파·rollback 계약 |
| IPC-R02 | latest publication Reader | exact Session createdRevision/provenance와 empty-page total·snapshot 명시 |
| IPC-R03 | idempotency resource_id nullable | NULL/Incomplete와 0/완료 구분·same key/different parent fence |
| IPC-R04 | 상태별 counter가 같은 모델 필드로 매핑 | typed 단계 receipt·source 누적 의미/기존 이력 보존 |
| IPC-R05 | Stage mutation/MarkValidated가 Run ID 중심 | current lease와 same-Tx mutation·sealed exact checkpoint 후보·순회 snapshot |
| IPC-R06 | 서로 다른 scope generation 집계·grant UPDATE FROM | scope-bound proof·삭제/발급/consume 선형화 전체 경로 검증 |
| IPC-R07 | partial unique/index·raw query/FK | predicate 범위/암묵 lock·실제 EXPLAIN 및 경합 증거 필요 |
| IPC-R08 | V10 운영 reconcile 존재 | 일반 자동 resolver와 구분·pause epoch/evidence·원 요청/키 복구 |

## 새 미실행 수용 계획

IPC-A01~A16은 이 상세화의 추가 계획이며 canonical TR-ACC·IST/NWR 계획을 대체하지 않는다. **모두 미실행**이다.

| ID | 조건/실행 | 기대 결과 |
|---|---|---|
| IPC-A01 | 각 P01~P14 소비자 binding·missing/closed/foreign/nested scope | Query/쓰기 수명 구분·pool fallback/다른 Tx 혼합 없음 |
| IPC-A02 | Session/Artifact Update 중간 CAS 0/overflow·반환 오류 swallow | nil error면 유효 receipt, 부분 성공 commit 없음·expected n→n+1 |
| IPC-A03 | same key/different parent와 replay·NULL resource row·Complete 경쟁 | namespace/parent 순서·Incomplete 구분·단일 정당한 resource·0 replay 금지 |
| IPC-A04 | admit 각 DML 지점 실패·기존 active Run/다른 result pair | Session/Run/Attempt/Dispatch/audit/mapping 전체 원자성·정본 pair |
| IPC-A05 | empty Book/초과 offset·list 중 상태/child/total 변경 | 같은 snapshot의 parent 판정·정확 total/items·stable bounded page |
| IPC-A06 | ACCEPTED pointer 오염·여러 publication·raw-only 뒤 조회 | exact provenance·손상 오류·다른 latest 대체/보존 결과 차단 없음 |
| IPC-A07 | 각 단계 claim crash·poll 성공/실패·legacy counter 인계 | 현재 nonce·정확 counter 증가/reset·임의 0/단계 혼용 없음 |
| IPC-A08 | lock 대기 중 lease/raw expiry·Tx 시작/statement/실제 clock 차이 | 정의한 선형화/시각·equality 준수·expired 저장 허용 없음 |
| IPC-A09 | create/update send intent commit 전후·timeout/409·V10 운영 복구 | 원 key/body/epoch/proof 보존·미접수 추정·새 token 회피 없음 |
| IPC-A10 | 여러 batch/section 순회 중 append/lease loss·MarkVerified 뒤 변경 | SealStage 전후 write 차단·동일 incarnation/proof·stale verified publication 없음 |
| IPC-A11 | 동일 stage identity 다른 content·sort-key legacy·callback 취소 | conflict·정본 순서·rows Close·DB/byte alias 수명 준수 |
| IPC-A12 | Publish Published/Existing·ACK full binding 차이·commit UNKNOWN | 정확 기존 receipt 또는 conflict·전체 원자성·중복 발행 없음 |
| IPC-A13 | 서로 다른 scope generation 값·grant 발급/consume와 삭제 경쟁 | scope-bound proof·정당한 stale ACK만 허용·삭제 우선권/보존 결과 유지 |
| IPC-A14 | public fence→parent와 Worker/retention/grant/control·FK/trigger 경합 | 전체 lock graph·역대기/우회 경로 식별·합의 순서 준수 |
| IPC-A15 | 대표 대형 fixture의 due/list/visit/publication/purge query | 실제 plan/scan/DB·heap/lock 비용·설정 상한 증거, 추정 성능 주장 금지 |
| IPC-A16 | Writer 중단·기존 ID/hash/nullable pin/count·pause/reconcile 인계 | TR 단일 writer·history/이력·원 identity/운영 proof 보존·다른 서비스 무변경 |

다음은 위 receipt/CAS·request fence·sealed checkpoint·scope proof의 source 차이를 통합 리뷰하고 채택/잔여 조건을 기록하는 단계다.
이후 Ledger/Analysis·교차 Workflow 상세 설계를 계속하며, 명시한 범위의 구현 전환 전에는 업무 코드를 생성하지 않는다.

근거: [V2](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql)·[V3](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V7](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V7__trading_result_stage_order.sql)·[V8](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)·[V10](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V10__trading_normalization_transition.sql)·
[Grant issue](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcArtifactGrantIssueStore.kt)·[Grant consume](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcArtifactGrantRedemptionStore.kt)·[Retention finish](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingArtifactRetentionAdapter.kt)·
[DB 인계](../../../engineering/DATABASE_HANDOVER.md)·[전체 persistence inventory](../../../engineering/CORE_PERSISTENCE_INVENTORY.md).
