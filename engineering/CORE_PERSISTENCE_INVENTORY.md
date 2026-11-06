# Core 저장 구현 조사와 Go 대응표

조사일: 2026-11-06. Core HEAD `6b3eaed1d6fd3187933eabbadc8efe1c097229a5`, context HEAD `cad8d3ed6bf55d92eb715fa8bcfd580aa8316b3f`.
이 문서는 checkout의 migration/코드/테스트를 읽은 정적 조사다. 실행 DB의 실제 schema/history,
데이터·프로세스 상태나 테스트 통과를 증명하지 않는다. 파일 SHA-256은 원본 파일 bytes의 식별자이며
Flyway checksum이 아니다. 개행만 정규화한 비교에는 `sha256TextLf`를 사용한다.
source 수정 여부는 인벤토리의 `matchesHeadText`로 구분한다.

## Migration 목록

| 파일 | 생성 테이블 | 변경 대상 |
|---|---|---|
| [V1__trading_account_book.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V1__trading_account_book.sql) | `members`, `trading_accounts`, `trading_books`, `trading_idempotency`, `trading_deletion_requests`, `trading_deleted_resources` | — |
| [V2__trading_import_artifacts.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql) | `trading_import_sessions`, `trading_source_artifacts` | `trading_deletion_requests` |
| [V3__trading_normalization_dispatch.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql) | `trading_normalization_runs`, `trading_normalization_attempts`, `trading_normalization_dispatches`, `trading_normalization_audit`, `trading_artifact_read_grants` | `trading_import_sessions` |
| [V4__trading_normalization_input_identity.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V4__trading_normalization_input_identity.sql) | — | `trading_normalization_runs` |
| [V5__trading_normalization_publication.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql) | `trading_normalization_result_staging`, `trading_normalization_staged_items`, `trading_ledger_revisions`, `trading_source_evidence_snapshots`, `trading_records`, `trading_ledger_revision_records`, `trading_ledger_review_units`, `trading_ledger_allocations`, `trading_normalization_ack_dispatches` | `trading_books`, `trading_import_sessions`, `trading_normalization_dispatches` |
| [V6__trading_result_delivery_policy.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V6__trading_result_delivery_policy.sql) | — | `trading_normalization_result_staging`, `trading_normalization_runs` |
| [V7__trading_result_stage_order.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V7__trading_result_stage_order.sql) | — | `trading_normalization_staged_items` |
| [V8__trading_analytics_input_supplement.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql) | `trading_ledger_analytics_supplement` | — |
| [V9__trading_normalization_result_pin.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql) | — | `trading_ledger_revisions`, `trading_normalization_dispatches`, `trading_normalization_runs` |
| [V10__trading_normalization_transition.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V10__trading_normalization_transition.sql) | `trading_normalization_transition`, `trading_normalization_transition_audit` | `trading_normalization_dispatches` |
| [V13__trading_deletion_checkpoints.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V13__trading_deletion_checkpoints.sql) | `trading_deletion_checkpoints`, `trading_deletion_object_tasks`, `trading_deletion_worksets`, `trading_deletion_session_tasks`, `trading_deletion_runtime_tasks`, `trading_deletion_dispatch_tasks`, `trading_deletion_revision_tasks` | `trading_deletion_requests` |
| [V14__trading_deletion_execution_leases.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V14__trading_deletion_execution_leases.sql) | `trading_deletion_copy_tasks` | `trading_deletion_object_tasks`, `trading_deletion_requests`, `trading_deletion_revision_tasks`, `trading_deletion_runtime_tasks`, `trading_deletion_worksets` |
| [V15__trading_raw_retention_retry.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V15__trading_raw_retention_retry.sql) | — | `trading_source_artifacts` |
| [V16__trading_raw_policy_clocks.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V16__trading_raw_policy_clocks.sql) | — | `trading_import_sessions` |
| [V17__trading_deletion_count_snapshot.sql](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/resources/db/migration/V17__trading_deletion_count_snapshot.sql) | — | `trading_deletion_requests` |

V11/V12가 Trading Review 폴더에 없는 것은 새 번호를 재사용할 근거가 아니다. Core 전체 migration
에는 다른 feature의 V11/V12와 V18~V21도 있다. 실행 DB의 Flyway history는 별도 확인해야 한다.

## 물리 테이블과 목표 소유권

| 기존 테이블 | 최초 파일 | Go 목표 소유자 | 처리 |
|---|---|---|---|
| `members` | `V1` | Core (이전 제외) | V1의 보조 생성문까지 그대로 복사 금지 |
| `trading_accounts` | `V1` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_books` | `V1` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_idempotency` | `V1` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_requests` | `V1` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deleted_resources` | `V1` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_import_sessions` | `V2` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_source_artifacts` | `V2` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_runs` | `V3` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_attempts` | `V3` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_dispatches` | `V3` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_audit` | `V3` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_artifact_read_grants` | `V3` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_result_staging` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_staged_items` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_ledger_revisions` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_source_evidence_snapshots` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_records` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_ledger_revision_records` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_ledger_review_units` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_ledger_allocations` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_ack_dispatches` | `V5` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_ledger_analytics_supplement` | `V8` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_transition` | `V10` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_normalization_transition_audit` | `V10` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_checkpoints` | `V13` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_object_tasks` | `V13` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_worksets` | `V13` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_session_tasks` | `V13` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_runtime_tasks` | `V13` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_dispatch_tasks` | `V13` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_revision_tasks` | `V13` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |
| `trading_deletion_copy_tasks` | `V14` | TradingRecord | ID·제약·이력 보존 후 adapter 인계 |

위 CREATE 목록은 historical source inventory이며 최종 catalog를 복원한 결과가 아니다.
ALTER의 DROP/ADD·trigger/function·부분 index·FK 변화는 원문과 실행 catalog를 함께 대조한다.
Analysis/Reprocessing table은 조사한 Trading Review migration CREATE 목록에 없다.
Analysis input supplement는 LedgerRevision의 불변 입력이므로 Analysis가 아닌 TradingRecord 소유다.
기존 `trading_idempotency`는 Record 기능 중심의 공용 물리 테이블이다. Analysis 접수 재사용 여부는
operation namespace·resource_id 타입과 보관 정책을 검토한 뒤 정하고 모듈별 임의 DDL을 금지한다.

## 기능 대응과 확인 근거

| 기능 | 기존 구현 | 목표 경계 | 보존할 의미 |
|---|---|---|---|
| Account/Book | [JpaTradingBookStoreAdapter.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JpaTradingBookStoreAdapter.kt) | Record account/book Store | owner/parent 잠금, version·immutable field 비교 |
| Normalization admission | [JdbcTradingNormalizationAdmissionAdapter.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationAdmissionAdapter.kt) | Record importing/normalization | 동일 Session active Run, 입력·result pair pin |
| Dispatch/lease | [JdbcTradingNormalizationRuntimeAdapter.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt) | Record Worker/runtime Store | unknown create, lease fencing, durable retry |
| 결과 staging/ACK | [JdbcTradingNormalizationResultStore.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt) | Record result/ackoutbox Store | bounded stage, 멱등 ACK, cleanup |
| Ledger 발행 | [JdbcLedgerRevisionPersistenceAdapter.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt) | Record PublicationStore | Revision/Session/Book pointer/Run/ACK 원자성 |
| 삭제 요청 count | [JdbcDeletionScopeInventory.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcDeletionScopeInventory.kt) | Record inventory + 향후 Analysis 참여 | 같은 command Tx, request-time snapshot |
| 삭제 진행 | [JdbcTradingDeletionWorkStore.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingDeletionWorkStore.kt) | Record checkpoint + Workflow | lease/checkpoint와 실제 부재 증명 |
| Analytics 입력 | [JdbcTradingAnalyticsRevisionReader.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt) | Record 공개 Revision projection | V2 supplement 직접 근거 보존 |
| 전환 gate | [JdbcTradingNormalizationTransitionGate.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationTransitionGate.kt) | 이관 절차/필요 시 Record capability | pause·불명확 create·advisory lock 의도 검토 |

## 확인된 이관 주의점

- V1에 `members` 생성과 owner FK가 있다. Go가 Member DDL을 소유한다는 의미가 아니다.
- BIGINT Account/Book/Session와 UUID Run/Revision, TEXT canonical record ID를 구분해 유지한다.
  공개 opaque string을 이유로 저장 ID를 모두 새 UUID로 바꾸지 않는다.
- V5의 오래된 발행 uniqueness는 V9가 result schema/hash pair를 포함하도록 바꾼다.
  V5만 보고 index를 설계하지 않는다. V8 supplement와 V9 pin backfill은 별도 migration이다.
- V17은 기존 count를 LEGACY_PARTIAL로 보존한다. Go 이관 시 live count로 과거 요청을 보정하지 않는다.
- JPA/JDBC의 @Transactional·DataSourceTransactionManager·Spring synchronization은 Go scope로 자동
  이전되지 않는다. publication 메서드의 @Transactional이 caller Tx 필수까지 보장한다고 추정하지 않는다.
- JdbcDeletionScopeInventory는 Analysis/Reprocessing 영속 runtime이 없다고 명시하고 해당 count를
  0으로 둔다. Go가 새 모델을 추가한 뒤 이 값을 그대로 복사하면 잘못된 count가 된다.
- 기존 normalization은 Session ACCEPTED와 Ledger 공개를 묶는다. 이 경로를 R2 비공개 준비에
  그대로 호출하면 부분 공개가 된다. 재처리 staging과 final publication 계약을 분리해야 한다.

## 기존 테스트와 Go에서 필요한 증거

[PostgresTradingReviewStoreTest.kt](https://github.com/refinvest-dev/core-api/blob/6b3eaed1d6fd3187933eabbadc8efe1c097229a5/tradingreview/adapter/persistence/src/test/kotlin/com/refinvest/core/tradingreview/adapter/persistence/PostgresTradingReviewStoreTest.kt)에는 다음 시나리오가 있다.

- `jpaAndJdbcShareDeletionFlushFreshReadsAndIdempotencyRollback`
- `bookDeletionPinsDescendantCountsBeforePurgeAndReplaysThem`
- `scopeInventoryCountsOwnedResourcesInOneSnapshotAndExcludesNormalizationFromAnalysis`
- `countSnapshotAndTombstoneRollbackTogetherAndTheRetryCapturesCurrentScope`
- `accountCountSnapshotFencesABookCreationWaitingOnTheSameParent`
- `v17PreservesLegacyCountsAndRemediationNeverInventsARequestTimeSnapshot`

이번 작업에서 이 테스트를 실행하지 않았다. 이들은 Go 테스트 구현의 비교 근거이며 성공 증거로
재사용하지 않는다. Go에서는 새 Analysis/Reprocessing 저장과 교차 Tx rollback·삭제/발행 경합을
추가 검증하고 context Acceptance Scenario ID에 대응시킨다.
