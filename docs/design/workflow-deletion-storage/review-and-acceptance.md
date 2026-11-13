# 삭제 저장 source 대조·기존 수용 계획 연결

상태: **문서/source 검토**. Go `4ff2ed75cee63f7eb0f2303d08ba59e500a4eb57`, Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` 기준이다.
제품은 Context [Lifecycle](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_DATA_LIFECYCLE.md)·[Persistence](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_PERSISTENCE.md)·
[Acceptance](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_ACCEPTANCE.md)·[Normalization runtime 삭제](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_RUNTIME_DELETION.md)가 정본이다.
[control DRAFT](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_DELETION_CONTROL_REVIEW_DRAFT.md)·ADR-079/WP01~04는 계속 미채택이다.

## DSD-R01~12 — source와 목표 저장 경계

| ID | 확인한 source | 이번 설계의 처리 |
|---|---|---|
| DSD-R01 | [DeleteBook](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/book/delete/DeleteTradingBookService.kt)의 claim→Account/Book lock·차단/count/request/mapping 한 Tx | public fence와 Guard 뒤 semantic 비교 분리·same Tx Analysis 영향 참여. 실제 deadlock 재현 주장은 아님 |
| DSD-R02 | [inventory](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcDeletionScopeInventory.kt)의 단일 query·상태 제한 없는 count·Analysis/Reprocessing 기본 0·Revision Session FK | 전 모듈 count/coverage·provenance descendant·private membership gate. 미구현 0을 absence로 포팅하지 않음 |
| DSD-R03 | [Checklist](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/valueobject/DeletionPurgeChecklist.kt)는 scope에서 required component 재구성 | 요청 당시 checklist 의미/정의 pin·legacy Restore 보존. 새 component/version 값을 여기서 채택하지 않음 |
| DSD-R04 | [WorkStore](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingDeletionWorkStore.kt)의 claim-time capture·별도 plan/finish·lease/version/시간 검사 | Go queue-only claim·parent-first plan/finish·post-lock current 시각·epoch/version 분리·전체 graph 검증 |
| DSD-R05 | [Purge service](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/deletion/purge/PurgeTradingDeletionService.kt)의 NOT_SUPPORTED 외부 구간·작은 plan·Pending/backoff | 네 단계 I/O 분리·정상 Pending/장애 counter 구분. source의 batch/lease/예산 수치를 Go 기본값으로 채택하지 않음 |
| DSD-R06 | [WorksetRows](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/DeletionWorksetRows.kt)는 원 locators/Session/Run/attempt/dispatch를 보존하고 local 취소·grant 제거 | 접수 closure 보존/늦은 상세 capture 조건·late identity·정본 source/scope generation 분리. source GREATEST를 내부 Guard로 복사하지 않음 |
| DSD-R07 | [ScopeRows](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/DeletionScopeRows.kt)의 child/remediation 판단은 Session task 관계와 component 개수 조건, primary purge/absence는 자기 SQL | Session 0개/root 이후 관계·exact coverage·모듈별 proof 필요. 개수/완료 상태만으로 새 전체 모델 부재 주장 금지 |
| DSD-R08 | [Remediation adapter](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingDeletionRemediationAdapter.kt)·[V14](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V14__trading_deletion_execution_leases.sql)는 원 FAILED와 새 workset 연결·원본 partial unique/remediation_of unique | 원 logical identity와 execution successor를 분리. 같은 scope/generation 새 attempt를 막지 않도록 제약/chain/legacy 후속 검증 |
| DSD-R09 | [V17](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V17__trading_deletion_count_snapshot.sql)의 기본 0/LEGACY_PARTIAL·[Root](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/DeletionRequest.kt)의 새 remediation requestedAt/backup due | count origin/provenance 보존·새 attempt와 원 SLA 이력/backup 보관 상한 구분. 현재 rows로 backfill 금지 |
| DSD-R10 | [Core runtime client](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/compute/src/main/kotlin/com/refinvest/core/tradingreview/adapter/compute/RestClientTradingRuntimeDeletionClient.kt)·[Compute deletion](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/normalization_deletion.py)의 exact identity/Run fence·실행 확인·180일 경과 receipt 정리 | Normalization에만 적용·current claim/전체 identity 검증·유한 remote fence 수명 검토. Pending/404/TTL을 absence로 보지 않음 |
| DSD-R11 | [ExternalPurger](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/deletion/purge/DeletionExternalPurger.kt)의 Object exists·workspace/Revision purge와 [Analytics jobs](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py)의 cancel/status/ACK/cleanup | backend incarnation/late write/shared adoption·Analytics actual absence 계약 공백을 별도 gate로 유지 |
| DSD-R12 | [status service](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/GetTradingDeletionRequestService.kt)의 owner-filtered Reader·[Go Runner](https://github.com/refinvest-dev/trading-review-api/blob/4ff2ed75cee63f7eb0f2303d08ba59e500a4eb57/internal/platform/database/runner.go)의 현재 기술 Scope | Root-independent status·순수 View와 command Store·same Tx binding. 기존 기술 CI를 새 삭제 업무 검증으로 승계하지 않음 |

이는 source의 보장 범위/목표 차이를 기록한 것이다. 데이터 손실·deadlock·삭제 실패·성능 회귀를 runtime에서 재현한 결과가 아니다.

## 기존 수용 계획에 추가로 확인할 저장 assertion

새 canonical/semantic 테스트 namespace를 만들지 않는다. 아래는 기존 시나리오를 구현할 때 확인할 구체 저장 조건이며 모두 미실행이다.

| 기존 시나리오/계획 | 이 설계가 요구하는 구체 확인 |
|---|---|
| TR-ACC-DELETE-001~005/009·T03-O05·IPC-A13 | raw-only/TTL이 retained Ledger/Analysis·input source pin을 지우지 않음. required component/coverage와 sourceGeneration 정확 대응 |
| DELETE-006~008/011·T02-C01~05·DCTRL-R01~03(후보) | same key·새 key/동일 scope·접수 각 DML/Analysis 실패에서 count/차단/request/mapping의 원자성·current Guard·세대 한 번 |
| DELETE-006~008·AST-A10/A22·APC-A14 | concurrent writer·DELETION_PENDING·private state·provenance descendant에서도 count/closure 일치. child 과거 count 합산 없음 |
| DELETE-009/010/013·AWR-A25/26·APC-A13 | create UNKNOWN/job ID 없는 실행·늦은 identity/파일·정본 receipt mismatch·Analytics 미확인에서 실제 부재/완료 오인 없음 |
| DELETE-012·AST-A23·DCTRL-R04~06(후보) | 외부 성공 뒤 crash·finish UNKNOWN·old claim/renewal 경쟁·부분 저장 실패에서 원 proof 재개·checkpoint/진행 전체 rollback·예산 보존 |
| DELETE-006/007/011/012·T03-O01~04·DCTRL-R05~10(후보) | Root/Session 0개·pending 또는 purge된 child·FAILED→새 remediation에서 exact coverage·request별 lease·원 count/FAILED 유지·순환 없음 |
| DELETE-003/006/007/013·APC-A05/A13 | shared/content-addressed resource adoption과 삭제 reservation·새 incarnation/late write 경쟁에서 retained/다른 owner 자원 보호 |
| DELETE-014·T02-C04·MIGRATION_PLAN | quarantine restore·ledger/key 철회·유한 remote fence·원본/remediation/legacy history/backup 인계 검증 |

canonical 전체 ID/Then은 [Context Acceptance](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_ACCEPTANCE.md), 기술 계획은
[T02/T03](../account-book-storage/control-and-overlap.md)·[Import](../importing-persistence/sql-locks-and-acceptance.md)·
[AST](../analysis-storage/review-and-acceptance.md)·[AWR](../analysis-worker/review-and-acceptance.md)·
[APC](../analysis-persistence/sql-locks-and-acceptance.md)·[Migration](../../../engineering/MIGRATION_PLAN.md)을 따른다.
DCTRL의 정확 의미/채택은 Context 후보에 있으며 문서 연결이 fixture/검증 성공을 뜻하지 않는다.

## 남은 gate와 다음 범위

| gate | 이번 상세화·남은 조건 |
|---|---|
| WF-G06/WR-G06 | count/closure·control/carrier·overlap/remediation·component proof를 상세화. Analytics actual absence·late create/write·증거 공유는 여전히 미확정 |
| WF-G04 | 삭제 control rank 추가 후보·모든 writer/암묵 FK/unique/cascade 목록. 실제 SQL/경합·ReprocessingRun rank 검증 필요 |
| WF-G07/WR-G07 | owner-filtered status·public/control actor 경계. Member/commit 선형화·Worker/operator profile·cascade/오류 projection 미확정 |
| WF-G08/WR-G08 | 원본/legacy count/checklist/ID/UNKNOWN·DB history·backup/단일 writer 인계의 실제 증거 필요 |
| WF-G01~03/05 | ADR-079 WP·child/private source/수명 조건은 삭제 문서에서 채택하지 않음. 다음 재처리 저장 설계의 입력 |

다음은 복합 재처리 저장/Tx·실행 단계다. 이후 소비자 Port/typed receipt·조건부 SQL/제약 후보·전체 graph를 통합 리뷰한다.
실제 SQL/DDL/EXPLAIN·새 Worker·semantic assertion·부하/authority·DB 인계·E2E는 미실행이다.
