# Analysis SQL·잠금·제약·수용 계획

상태: [상세 계약](README.md)의 source 조사/설계 후보. 실제 catalog/history·migration 적용·SQL/EXPLAIN·DB 경합 검증을 실행하지 않았다.
같은 PostgreSQL의 TR만 Go로 인계하고 Core TR writer/Worker는 중단한다. 상시 dual-write·Core/Compute 소유 table 이관을 요구하지 않는다.

## 논리 저장 구조와 index 후보

| 저장 경계 | 필요한 제약/연결 | query/index 후보·미확인 |
|---|---|---|
| Run | owner/Book/exact source·원 config/version·version·상태별 필수값·NORMAL/private 노출 구분 | owner/Book/exposure·createdAt DESC/ID tie-break; full union 조회/삭제 범위 |
| logical claim/success | 채택할 canonical scope/spec/key의 active·한 successful result와 full source binding | 같은 canonical key의 claim fence. active 상태 predicate가 준비/UNKNOWN/private 경로를 빠뜨리지 않는지 검증 |
| request mapping | owner/operation/key NOT NULL unique·원 fingerprint/resolve receipt·typed resource ref | namespace lock/replay·NULL legacy·root-independent 제어 수명 |
| complete input binding/adoption | Run당 once-only complete pair·identity/hash·원 resource incarnation/ref | Run unique·공유 resource guard·삭제 reservation과 원자 채택 |
| dispatch/claim | Run/phase·원 send fence/intent·nonce/epoch·row version·due/lease/counter | phase/due/ID·phase별 eligibility/lease·UNKNOWN 전용 조회 |
| create intent/job binding | 원 create namespace/key·stable fingerprint/body ref·원 effect 상태·Run당 고정 job binding | 실제 Compute key namespace에 맞춘 unique. 알려진 job의 다른 job ID upsert 금지 |
| grant intent/receipt | 독립 update namespace/key·full body hash·job/expected→next tuple·한 unresolved intent | job/unresolved·update key. START_RETRY의 next token 재사용 방지와 REPLACE의 같은 token 허용 분리 |
| stage/batch/items | Run+incarnation·descriptor/seal·section/batch ID/fingerprint·원 item identity/order | stage/section/정본 sort key·batch unique·item unique·cleanup 범위 |
| published result/selection | Run당 한 result·exact verified stage/source·immutable typed content/원 hashes | result/metric/role/reason/unit·UTF-16 sort key·distinct unit vs membership count·complete chain |
| ACK Outbox | 한 decision의 immutable key/body/hash·Run/job/payload/attempt/generation/disposition | due/ID·원 decision의 unique·root purge 후 control/보관 |
| lifecycle/resource cleanup | request/scope/generation/component·bounded checkpoint·resource deletion/adoption fence | request/component/state/due·shared 참조/active I/O/UNKNOWN·실제 부재 |

`UNIQUE(logical_key, result_hash)`만으로 한 key의 성공 유일성을 만들지 않는다. 다른 hash의 두 결과를 허용하기 때문이다.
우선안은 **채택한 canonical scope/spec/key 하나당 success binding 하나**이며 같은 hash라도 source가 다르면 AP01에 따라 판정한다.
publish 의도·RevisionID·새 scope를 logical hash에 임의 추가하지 않는다. AP01 exact projection/실패 재접수 전에는 구체 unique DDL을 확정하지 않는다.

Row CHECK는 pending 입력 pair의 all-or-none, COMPLETED의 result/hash/stamp·실패 상태 필수값 등 자기 row shape를 보완한다.
required column은 NOT NULL을 명시하고 nullable composite key로 FK/unique를 우회하지 않는다.
CHECK 하나로 여섯 section·다른 table의 결과/ACK·전체 membership closure가 존재함을 보장한다고 하지 않는다.
그 보장은 FK/unique·봉인된 불변 namespace/검증 receipt·같은 publication Tx 및 실제 테스트로 나눈다.
근거: [PostgreSQL 17 제약](https://www.postgresql.org/docs/17/ddl-constraints.html).

## FK·불변성·정렬/값

같은 DB의 Analysis→Record source 참조 FK는 소유권을 바꾸지 않지만 stable source identity/Book scope·private R2 적용 시점·삭제 순서를
Record migration 소유자와 함께 확정해야 한다. Analysis SQL의 Record table 직접 조회/갱신 권한을 의미하지 않는다.
큰 stage의 원 참조는 prepared Record proof로 검증하고, 아직 없는 public R2 row에 조기 FK를 걸어 R2를 먼저 공개하지 않는다.
cross-module 무조건 CASCADE로 Analysis cancel/control/ACK를 건너뛰지 않는다. source purge 전에 모듈 cleanup을 조율하는 제약/명시 삭제 순서를 검증한다.
Compute job/attempt table에는 Go FK/직접 SQL을 두지 않는다. opaque remote identity/receipt와 HTTP 계약으로만 협력한다.

원 bytes/hash·decimal string/sourceScale·null/false/0/[]·시간은 필드별 round-trip 기준을 정의한다.
JSONB 조회 text를 원 transport bytes로 사용하거나 numeric/문자 정규화로 hash 입력을 바꾸지 않는다. 원 canonical/transport ref와 조회용 index를 분리한다.
신규 Aggregate Snowflake와 legacy UUID/bigint·Compute/token/section item ID는 별도 typed 의미로 보존한다. `?::uuid`·전역 숫자 ID 변환·새 기본값 backfill은 하지 않는다.
section/selection 정렬은 검증된 UTF-16 derived key·원 ID를 함께 보관하는 후보이며 단순 UTF-8 C collation과 동치라고 하지 않는다.
Run list의 별도 tie-break/metadata 시각과 원 payload/hash 시각을 혼용하지 않는다.

## 잠금 graph·숨은 경합

| 경로 | 선점/검증 후보 |
|---|---|
| public 접수 | request namespace fence→검증 carrier→Account/Book·필요 source Session/Artifact/NormalizationRun→current Guard/semantic claim→논리 claim→AnalysisRun→Dispatch·후속 row |
| Worker 상태/공개 | queue-only claim commit→새 parent-first Tx→필요 logical fence→AnalysisRun→Dispatch→intent/stage/batch/result/ACK |
| shared adoption/cleanup reservation | 필요한 parent/Run/Dispatch/control 선점 뒤 resource guard를 안정 ID 순서로 획득·참조/새 adoption 차단 검증 |
| queue/ACK/cleanup claim | 대상 queue row만 짧게 선점·commit. same Tx에서 parent를 추가로 기다리지 않음 |
| composite 공개 | Workflow가 source/target parent 집합·모듈별 logical/Run·두 stage/lineage/pointer를 미리 정한 순서로 선점 |
| 삭제/control | 같은 parent·Record Guard/count/checklist·Analysis 차단/정당 control. root 소멸 뒤 carrier/권위를 생략하지 않음 |

stable parent/source/target 집합은 가능한 한 선점 전에 확정한다. logical claim이 다른 source/Book을 가리키면 현재 대상 권한 아래
승인된 conflict로 판정하며 claim을 잡은 뒤 추가 parent를 역순으로 기다리거나 다른 source Run을 반환하지 않는다.
모든 관련 writer·FK key-share·unique/ON CONFLICT·trigger·삭제 cascade의 암묵 잠금을 graph에 포함한다.
`FOR UPDATE OF a,b`의 alias 순서가 실제 잠금 순서라는 가정은 하지 않는다. 다중 scope의 기존 ReprocessingRun/control row rank도 Workflow와 함께 검증한다.
parent-only coarse lock이 경합을 줄이는 최종 최적화라는 뜻은 아니다. 범위를 줄이기 전에 동시 조회/삭제/발행의 전 참여를 입증한다.

SQL unique violation/부분 DML 오류 뒤 같은 실패 Tx에서 SELECT해 Existing을 확정하지 않는다. callback 오류로 rollback한 뒤 필요 시
새 bound Tx에서 원 fence/권위 상태를 복구한다. 예상 중복의 ON CONFLICT DO NOTHING은 예외이나 full payload/현재 권위를 다시 확인해야 한다.
자동 savepoint·개별 SQL만 retry·외부 I/O 포함 Use Case replay는 도입하지 않는다. 40001/40P01 DB-only opt-in과 UNKNOWN/40003은 기존 Runner 규칙을 따른다.

index 존재는 plan 사용/성능의 증거가 아니다. 실제 predicate·ORDER BY·FK와 같은 parameter/prepared plan에서 검증한다.
특히 phase/상태를 매개변수화한 query가 partial index predicate를 planner에 입증하는지 확인한다. unique enforcement와 index scan 선택은 별개다.
근거: [PostgreSQL partial index](https://www.postgresql.org/docs/17/indexes-partial.html).
bounded page도 count/offset·fan-out/JSON aggregation·잠금 대기 비용이 있다. 격리 integration DB의 fixture·EXPLAIN/rows/buffers·wait/latency·장애 증거는 후속이다.

## source 대조 8건

| ID | 관측 source | 상세 계약의 처리 |
|---|---|---|
| APC-R01 | [Core Analytics Reader](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt)의 UUID/parent SHARE·분리 visit | opaque/mixed ID·Record 공개 source·bound read snapshot·full page/완전 batch와 정렬 검증 |
| APC-R02 | [Core idempotency adapter](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingIdempotencyStoreAdapter.kt)의 INSERT/다음 SELECT·nullable Long resource | AcquireFence/Guard 뒤 Compare 분리·NULL과 0 구분·typed resource·원 resolve receipt |
| APC-R03 | [V5 stage/발행](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V7 sort key](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V7__trading_result_stage_order.sql) | source의 Run 중심 stage/VALIDATED·index를 Analytics 완성형으로 보지 않음. incarnation/batch/seal/검증 receipt·원 정렬 결속 |
| APC-R04 | [V8 supplement](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·[V9 result pair](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql) | exact V2/0-unit·pair/FK·불변 proof·private R2 source 설계. 기존 이력 자동 replay/backfill 금지 |
| APC-R05 | [Compute 0016](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/migrations/0016_create_trading_analytics_jobs.sql)의 별도 runtime/attempt/receipt/payload·cascade·partial index | Compute 소유 유지·Go 장기 Run/Outbox와 분리. 유한 remote receipt를 영구 replay 보장으로 사용하지 않음 |
| APC-R06 | [Compute repository](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py)의 key/first grant receipt·lease/token·CURRENT_TIMESTAMP·ACK | 원 intent/effect와 current 관측 분리·Go epoch/row version·post-lock clock·고정 ACK/CAS |
| APC-R07 | [Go Runner](https://github.com/refinvest-dev/trading-review-api/blob/117fb0d48ca567718e9f0c4d9ed37bc7aeedf64a/internal/platform/database/runner.go)의 현재 Scope Exec/Scan·수명/UNKNOWN | 실제 batch/row 방문이 필요하면 platform/adapter의 bounded API와 Close 수명을 구현 시 확장. 부족한 API 때문에 pool로 우회하지 않음 |
| APC-R08 | [V17 historical count](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V17__trading_deletion_count_snapshot.sql)의 LEGACY_PARTIAL·[Normalization runtime 삭제](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_RUNTIME_DELETION.md) | 과거 count를 live count/0으로 확정하지 않음·Analytics actual absence 계약과 정상/control 경계를 별도 유지 |

## 새 수용 계획 — 16개 모두 미실행

| ID | 시나리오 | 필요한 Then/기존 연결 |
|---|---|---|
| APC-A01 | P01~15 missing/closed/foreign/nested scope·Tx capability 보관 | pool fallback/다른 Tx 혼합 없음·수명 검증·순수 View와 Root 분리 |
| APC-A02 | same key/different Book·ON CONFLICT snapshot·legacy NULL resource | Guard 뒤 동등성·다음 잠긴 row·단일 원 receipt·0/빈 ID Replay 없음 |
| APC-A03 | logical active/success·같은 hash 다른 Revision·다른 result hash | 채택한 canonical key의 한 성공/full source·AP01 conflict·미정 정책 SQL 우회 없음 |
| APC-A04 | Run Update CAS 0/overflow·Admit 단계별 DML 실패 | expected n→n+1·정확 오류/원자 rollback·부분 Run/dispatch/mapping 없음 |
| APC-A05 | one input/동시 BindOnce·resource deleting/shared adoption·bind UNKNOWN | complete pair 한 번·삭제 fence/원 receipt·다른 Run/채택 가능 파일 보존 |
| APC-A06 | phase별 queue claim·UNKNOWN misclaim·FK/trigger/행 잠금 경합 | eligibility/후속 phase 보존·queue→parent 역순 없음·empty claim 정상 |
| APC-A07 | renew/완료 동시 실행·새 epoch·lock wait로 만료·counter overflow | 원 nonce/epoch와 current row version·post-lock clock·old Worker 거절·정상 renewal 때문에 거짓 상실 없음 |
| APC-A08 | create 202/200·prevalidation 503·bounded key 보관 창·receipt commit UNKNOWN | exact job 고정·원 intent 복구·이전 효과 미확정/보관 창 밖 새 job 생성 없음; AWR-A06~08 |
| APC-A09 | grant mode/next token·최초 receipt 뒤 더 높은 status·expired UNKNOWN | REPLACE/START 제약 구분·한 unresolved intent·effect/current 분리·새 key/body로 회피 없음 |
| APC-A10 | immutable batch replay/충돌·부분 insert·seal/MarkVerified 경쟁 | full fingerprint Existing·checkpoint 원자성·seal 뒤 내용 변경 없음·exact incarnation |
| APC-A11 | 일반/복합 공개·private R2 FK·pointer/ACK 실패·commit UNKNOWN | source/Run/result/pair/Outbox 전체 원자성·R1/A1 또는 새 전체 pair·조기 공개/중복 없음 |
| APC-A12 | ACK delivery 유실·root purge·expiry 전후 404/409/410 | 원 고정 body/disposition·정당 control·정확 종료/incident·실제 부재 오인 없음 |
| APC-A13 | shared cleanup reservation·새 adoption/늦은 I/O·원격 absence 미확인 | 새 참조 차단·실제 proof/같은 request-generation checkpoint·미확인 전체 완료 금지 |
| APC-A14 | empty/out-of-range page·Unicode order·Record missing chain·동시 삭제 | total/items/Guard 일관·정본 sort key·complete batch·의미 다른 count/skip 없음 |
| APC-A15 | candidate constraint/FK/index의 실제 plan·큰 dataset/fan-out·prepared query | 필요한 uniqueness·상태 predicate·plan/메모리/lock 비용·실제 격리 fixture 증거 |
| APC-A16 | mixed ID/JSON/decimal/시각·legacy count/lineage/UNKNOWN intent 인계 | 원 값/hash/정책/참조·미확인 이력 보존·Core TR 중단·실제 history/복구 증거 |

이번은 문서/source 검토다. 16개 계획·SQL/DDL/EXPLAIN·실제 DB/부하/E2E·새 Analytics runtime 계약 검증은 미실행이다.
기존 AST/AWR/AND/AUC/AR·canonical TR-ACC ID와 실제 수용 fixture를 구현 시 연결한다.
후속 [Analysis 통합 판정](../analysis-decisions.md)·[리뷰 기록](../../../engineering/ANALYSIS_INTEGRATED_DESIGN_REVIEW.md)에서
Domain→Use Case→HTTP→저장/Worker/Port의 문서 불일치/생략을 보완하고 AT-T01~09·기존 계획/제품/증적 gate를 연결했다.
다음은 Workflow 삭제·복합 재처리 상세 설계이며 명시 업무 구현 범위와 정책 채택은 별도로 검토한다.
