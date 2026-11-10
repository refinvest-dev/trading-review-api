# Import 저장 source 리뷰·미실행 수용 계획

상태: [구현 전 저장 검토](README.md). 아래는 관측/권장안과 **미실행** 계획이다.
새 Go Store/SQL·운영 데이터 변경이나 실제 경합/성능/인계 완료를 주장하지 않는다.

## source 차이·검토 항목

| ID | source 관측 | Go 검토/후속 조건 |
|---|---|---|
| IST-R01 | Reader가 Session Aggregate/current Run을 복원, Store.find는 forUpdate bool로 분기 | Query projection·bounded batch/snapshot과 Tx-bound command LoadByID 분리. 모든 read에 lock을 강제하지 않음 |
| IST-R02 | 일반 Update의 WritePlan이 변경 whitelist/두 slot을 검사, Admit/Publish가 별도 원자 변경 | Insert/expected Update·AdmissionWriter·PublicationStore 책임 분리. bool false/부분 DML 뒤 정상 commit 금지 |
| IST-R03 | Run.started_at은 nullable, AdmissionRows는 Attempt.started_at에 Run.createdAt 저장 | attempt 접수/실행 시각 의미를 구분해 보존·매핑. elapsed/budget 시작점으로 자동 해석 금지 |
| IST-R04 | Publication은 lock 뒤 host clock 재관측, retention finish는 lock 뒤 DB clock, 일부 queue는 caller now 사용 | 경로별 lock 대기/clock·TTL/lease equality를 검증. pin 시각과 실제 현재성 판정 분리 |
| IST-R05 | Admission·Publication·일반 Update·삭제 claim의 실제 lock 순서가 다름 | 부모 fence·queue/Artifact-only/control까지 전체 graph 검증. source SQL 조각만으로 전체 안전/위반 단정 금지 |
| IST-R06 | publishedForSession이 현재 ACCEPTED/부모 상태로 필터 후 published_at 최신 1개 선택 | 정확 createdRevision/Run/provenance와 result pair를 결속한 projection. 다른 latest로 저장 이상 보정 금지 |
| IST-R07 | public A/B fingerprint와 bigint resource_id mapping·claim/complete, NULL은 실제 완료 값과 다름 | operation별 codec/최초 policy·semantic equality 보존. 미완료/UNKNOWN을 0/replay 성공으로 보정하지 않음 |
| IST-R08 | Stage rows는 section/identity별 저장·UTF-16 sort key, Publication은 DB bulk copy/JSON 집계 | bounded Go heap과 DB 비용 구분. 짧은 공개 Tx 목표·immutable visibility 대안/DDL/read filter는 실측/리뷰 후 |
| IST-R09 | ACK enqueue의 key는 Run/job/payload/disposition 기반, 충돌은 DO NOTHING; 앞선 publication binding/기존 ACK 검증 존재 | 단순 key/helper만으로 전역 안전/위반 단정하지 않고 full identity/hash/generation/disposition·durable replay를 계약으로 보장 |
| IST-R10 | legacy nullable input/delivery pin·V9 V1 backfill/pair trigger·V16 근거 기반 clock·V17 legacy count | 적용 history/row proof와 source generation의 Scope 의미를 보존. current/default·live count로 임의 backfill/정상화 금지 |

입력 fingerprint/filename·VersionSet·추가 response 필드/오류의 정책 후보는 [기존 계약 리뷰](../importing-contract-review.md)를 따른다.
Go 저장 설계가 IC-P01~P06을 새로 채택하거나 이전 ID/현재 production schema를 덮어쓰는 근거가 아니다.
revision guard는 current data lifecycle을 보며 immutable source raw generation/가용성을 보존된 결과 접근의 단일 조건으로 쓰지 않는다.

## 미실행 수용 계획

로컬 IST-A ID는 canonical TR-ACC·Domain IMP-D·Use Case IUC-A·Context 초안 계획을 대체하지 않는다.
Given/When/Then은 구현 범위를 확정한 뒤 실제 PostgreSQL/Storage/Compute·fault injection fixture로 구체화한다.

| 계획 ID | 조건/실행 | 기대 결과 |
|---|---|---|
| IST-A01 | Tx 누락·종료 bound capability·foreign pool·nested Runner | pool fallback 없음·명확 오류·부분 저장 없음 |
| IST-A02 | Create Insert와 mapping 사이 오류·같은 key/다른 Book 동시 요청 | 하나의 Session/완료 mapping 또는 전체 rollback·정당한 conflict |
| IST-A03 | loaded n 변경·동시 version/generation/head 변화·0 rows | stale/삭제/lease/부재·입력 mismatch 문맥 분류, n+1/원자 저장·잘못된 성공 없음 |
| IST-A04 | 두 artifact slot·추가/변경·Domain/Restore 손상 | bounded Root·허용 전이/immutable descriptor, 잘못된 저장을 400/기본 pin으로 보정 금지 |
| IST-A05 | Validate/Retry 각 DML 지점 실패·active Run/Dispatch 경쟁 | Session/Run/Attempt/Dispatch/audit/mapping 전체 원자성·head/unique 일치 |
| IST-A06 | 부모-first와 queue/삭제·artifact-only 경로 경쟁·반대 입력 순서 | 합의 lock graph·stable lock order, claim Tx의 parent 역대기 없음·lost update 방지 |
| IST-A07 | claim 직후 재선점·동일 worker ID의 오래된 attempt·late receipt | 새 token/version/lease로 stale 거절, ticket/current generation 덮어쓰기 없음 |
| IST-A08 | lock 대기 중 lease/raw expiry equality·host/DB clock 차이 | fresh 관측 기준과 합의 경계 적용·expired 채택/발행 없음·pin 시간은 보존 |
| IST-A09 | Object 검증 후 slot/key conflict·DB fail/UNKNOWN·process crash | adopted Object 보호·단일 role/mapping·원 key/fence 복구·cleanup 재개 |
| IST-A10 | replay/orphan cleanup·active publication workspace/copy와 purge 경합 | active/채택 resource 오삭제 없음·grace/lease/reference/unknown 해소·실제 부재 확인 |
| IST-A11 | 원 payload hash/size·서로 다른 transport/semantic hash·large 수신 | bounded spool/parse·각 hash 독립 검증·누락/다른 descriptor stage 재사용 금지 |
| IST-A12 | 중복 section/identity·같은 count 다른 값·Unicode 정렬·lease 상실 | exact item 재수신만 허용·정본 hash/count/order·동일 Tx stage fencing |
| IST-A13 | 검증 완료 뒤 다른 attempt/stage 변경·publication current Guard 변경 | validated checkpoint의 exact binding 유지 또는 발행 금지·일반 query 미노출 |
| IST-A14 | publication 각 저장 단계 오류·중복 결과·같은 identity 다른 resultHash | 전체 rollback/기존 성공 수렴·불변 위반 거절·pointer/ACK 일부 commit 없음 |
| IST-A15 | Book별 revisionNumber 경쟁/overflow·여러 Session 같은 raw | 번호/성공 unique·Session provenance 유지·다른 입력을 raw hash만으로 합치지 않음 |
| IST-A16 | 대형 stage→bulk publication/JSON 집계·DB budget 실패 | Go heap/DB 작업/lock 시간 각각 측정·실패 복구, 짧은 Tx/SLO를 측정 없이 주장하지 않음 |
| IST-A17 | V2 supplement 누락/중복/evidence 불일치·V1 legacy | 원자 발행·1:1 검증, 누락 금액/근거 0 추정·V1 가짜 보충 row 없음 |
| IST-A18 | commit 후 ACK 실패/직후 crash·같은 key 다른 payload binding | 결과 재발행 없이 exact ACK 재전송·다른 hash/generation/disposition conflict |
| IST-A19 | bigint/UUID·JSONB roundtrip·NULL pin/0/미계산·metadata precision/column 길이 | legacy/key/hash 보존·typed 의미/필드별 규약·current/default/truncation 보정 없음 |
| IST-A20 | Get/List/quality의 parent/status/report/items/count 동시 변화 | 합의 read snapshot·createdRevision/report 결속·bounded []·staging/다른 latest 대체 금지 |
| IST-A21 | raw-only 삭제/TTL 뒤 Revision/Analysis 조회·새 분석/늦은 normalization | 보존 결과 허용·관련 raw/정규화 차단, 원 source generation을 data Guard와 혼동하지 않음 |
| IST-A22 | Session 삭제와 Analysis 발행/재처리·공유 provenance·count 변경 | 정확 immutable closure·요청 count/checklist·같은 모듈 Tx·삭제 우선권 |
| IST-A23 | purge 일부 실패/lease 재선점·Root purge 뒤 replay/status/remediation | control/정당한 owner 접근 유지·checkpoint 재개·부재 proof 없이 COMPLETED 금지 |
| IST-A24 | cutover·legacy pin/backfill/history·미확정 create/ACK·Core 재기동 | 단일 TR writer·정확 인계/rollback·다른 서비스 테이블 보존·원 key/job/clock 불변 |

## 다음 상세화와 적용 조건

1. 실제 9개 consumer의 Row/Snapshot/port 서명·atomic receipt와 전체 SQL/제약/Index·예상 query plan을 확정한다.
2. Worker grant/submit/poll/stage/publication/ACK/cleanup별 입력·lease/counter/budget·checkpoint·취소/폐기를 실행 카드로 나눈다.
3. 정확한 authority/profile·쓰기 차단 선형화·제품 후보/오류 mapping·실제 target/history·ID/운영 인계를 별도 수용한다.
4. 확정한 구현 범위와 acceptance를 명시한 뒤 업무 코드로 전환한다. 일반 다음 요청·schema/문서 CI 성공은 자동 구현 전환이 아니다.

## 근거 source

[Store](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/importsession/TradingImportSessionStore.kt)·[Reader](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/importsession/TradingImportSessionReader.kt)·[Store adapter](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JpaTradingImportSessionStoreAdapter.kt)·[Snapshots](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingImportSessionSnapshots.kt)·[WritePlan](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingImportSessionWritePlan.kt),
[Admission port](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/normalization/TradingNormalizationAdmission.kt)·[Admission adapter](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationAdmissionAdapter.kt)·[Admission rows](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAdmissionRows.kt),
[Stage port](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/normalization/TradingNormalizationResultStore.kt)·[Stage adapter](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[Runtime](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt)·[Worker lifecycle](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationWorkerLifecycle.kt),
[Publication](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[Publication Reader](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingLedgerPublicationReader.kt)·[ACK rows](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAcknowledgementRows.kt),
[Retention](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingArtifactRetentionAdapter.kt)·[Storage](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/storage/raw/RawArtifactStorage.kt)·[Orphan](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingRawOrphanCleanupService.kt)·[Run mapper](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationRunPersistenceMapper.kt),
[V2](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql)·[V3](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·[V4](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V4__trading_normalization_input_identity.sql)·[V5](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V6](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V6__trading_result_delivery_policy.sql)·[V7](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V7__trading_result_stage_order.sql)·[V8](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)·[V16](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V16__trading_raw_policy_clocks.sql)·[V17](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V17__trading_deletion_count_snapshot.sql).
