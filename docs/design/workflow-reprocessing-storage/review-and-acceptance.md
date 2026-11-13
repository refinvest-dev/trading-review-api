# 재처리 저장 source 대조·기존 수용 연결

상태: **문서/source 리뷰**. Go `3c8dfc925cd52bdc7ec2be3edc7471664e805676`, Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` 기준이다.
정본은 Context [Versioning](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_VERSIONING.md)·[Persistence](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_PERSISTENCE.md)·
[Lifecycle](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_DATA_LIFECYCLE.md)·[Acceptance](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_ACCEPTANCE.md)다.
ADR-079/WP01~04·ADR-073·AP/LP 및 삭제 control 후보의 merge는 정책 채택이 아니다.

## RSD-R01~12 — source와 저장 설계

| ID | 관측 근거 | 이번 상세화/남은 조건 |
|---|---|---|
| RSD-R01 | [Versioning](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_VERSIONING.md)·[WP01/02](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_DRAFT.md)의 logical/full binding·outputs·실패 Run/동기 오류 차이 | 원 key/pin과 응답 의미 보존·durable rejection commit 뒤 오류 변환·제품 schema/profile gate |
| RSD-R02 | [Core domain](https://github.com/refinvest-dev/core-api/tree/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/domain/src/main)·[application](https://github.com/refinvest-dev/core-api/tree/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main) 조사에서 reprocessing은 count 참조만 있고 Domain/application 실행은 확인되지 않음 | 기존 Core 재처리 runtime을 포팅 완료로 가정하지 않음. 실제 state/receipt/SQL은 별도 구현 범위 |
| RSD-R03 | [Core V3](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)의 ordinary active-session unique·normalization Run/Dispatch·Session head | accepted Session/createdRevision 보존·child namespace/active/fence·FK를 별도 검증. Compute 제약으로 오해하지 않음 |
| RSD-R04 | [Ledger publication adapter](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)의 VALIDATING/head/createdRevision 검사와 기존 ACCEPTED 결과 처리 | 별도 prepared publication이 필요. bool skip/기존 Session 재개로 R2만 조기 공개하지 않음 |
| RSD-R05 | [Analytics input builder](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt)·[Reader](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt)의 published V2·UUID·분리 visit/Storage I/O | purpose-bound private read/export·stable mixed ID·두 입력 BindOnce·bounded I/O와 Tx 분리. private R2에 원 Reader를 그대로 적용하지 않음 |
| RSD-R06 | [Core V8](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)의 supplement/FK·결과 pair/불변 pin | private/public stable namespace·incarnation·V2 zero-unit proof·최종 constraint/승격 비용은 WF-G03 |
| RSD-R07 | [Normalization DTO](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/api/schemas/trading_review_jobs.py)·[admission](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/normalization_jobs.py)의 strict Session/input identity·두 raw role·exact target/terms/hash 검사 | purpose/operationKind 임의 추가 금지·별도 child profile·원 create/grant/effect/result/삭제 binding 필요 |
| RSD-R08 | [Python reconstruction](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/reconstruction.py)에 순수 복원 계산이 존재 | canonical/terms/migration 입력 durable job 지원으로 확대 해석하지 않음. Go가 계산을 재구현하거나 raw normalization으로 대체하지 않음 |
| RSD-R09 | [Analytics DTO](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/api/schemas/trading_analytics_jobs.py)의 exact 3 Metric·Finding disabled literal·strict create/input | RERUN_ANALYTICS와 Finding-only 구분·private R2 input/hash closure·unsupported target/fallback 정책 미채택 |
| RSD-R10 | [Analytics repository](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py)의 원 receipt/current status·cancel·payload/ACK expiry·cleanup | create/grant UNKNOWN과 first effect/current 구분·고정 ACK·유한 replay·COMPLETED와 actual absence 분리 |
| RSD-R11 | [Go Runner](https://github.com/refinvest-dev/trading-review-api/blob/3c8dfc925cd52bdc7ec2be3edc7471664e805676/internal/platform/database/runner.go)·[LUC-08](../ledger-usecases/publication.md)·[APC-P13](../analysis-persistence/stage-publication-and-lifecycle.md)의 기존 기술 구현/참여 설계 | 동일 실제 Tx의 별도 module capability·parent와 child lease/준비 receipt 구분. 새 업무 바인딩/수용 완료 아님 |
| RSD-R12 | [ADR-073](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md)·[삭제 저장](../workflow-deletion-storage/README.md)의 private 결정 창/새 custody·actual absence/control 조건 | cutoff/새 ACK/무기한 stage 채택 없음·commit UNKNOWN 보호·ReprocessingRun/control rank는 실제 전체 graph 검증 대기 |

RSD는 관측/설계 대조 ID이며 새 canonical Acceptance나 runtime 버그 재현 결과가 아니다.
Core의 순서·JSON/UUID·단일 Session 가정을 검토 없이 Go 설계에 복제하지 않는다.

## 기존 수용 계획에 연결할 저장 assertion — 모두 미실행

| 기존 Scenario/계획 | 이번 상세화에서 확인할 Then |
|---|---|
| TR-ACC-REPROCESS-001/003·WR-DRAFT-01/02/10/11 | output별 exact child만 생성·accepted Session/head 보존·unsupported canonical/child surface 우회 없음 |
| REPROCESS-002/008·DELETE-005·WR-DRAFT-03~06 | WP02 채택 시 실패 Run/원 receipt가 commit되고 Dispatch 없음·진짜 저장 오류는 rollback·원 410/422/202 의미 replay |
| REPROCESS-007/009·WR-DRAFT-07~09 | public/logical/full binding·failed parent/새 key·단일 successor·원 FAILED/mapping 보존·UNKNOWN/취소 자동 retry 없음 |
| REPROCESS-004~006·WR-DRAFT-11/12·AUC-A05/AND-A04 | retained V2/Metric/evidence exact compatibility·Finding-only 지원 조건·raw-only 보존·private ID/input/export/hash 일치 |
| REPROCESS-009/010·AST-A11~15·APC-A07/A10/A11 | same sealed incarnation·parent/child lease 분리·prepared receipt 이후 child lease 해제·부분 DML/renew 경쟁에서 전체 원자성 |
| REPROCESS-010·WR-DRAFT-12/13·LUC-A16/17 | R2/A2·lineage/difference·허용 pair·parent/logical success/각 Outbox 일괄 공개·CURRENT pair 변경 뒤도 원 성공 receipt 복구 |
| REPROCESS-009~011·WR-DRAFT-13/14·AWR-A22~26·APC-A11~13 | cancel/실패/삭제와 공개의 CAS·각 UNKNOWN 원 effect·새 stale 사유/반쪽 공개/미확인 orphan purge 없음 |
| REPROCESS-010/011·RACK-DRAFT-01~12·AND-A18 | 미채택 판단 창/ACK expiry·prepare≠PERSISTED·late create/cleanup·exact policy 없이 무기한 보관/새 오류 없음 |
| REPROCESS-012/013·기존 Workflow 수용 연결 | summary의 원 version/참조·다른 Metric 값은 병렬 설명, comparable trend/전체 기간 series는 별도 기존 gate |

정확 ID/Then은 [Context Acceptance](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_ACCEPTANCE.md)·
[WR-DRAFT](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_ACCEPTANCE_DRAFT.md)·[RACK-DRAFT](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md)가 정본/후보다.
Go 계획은 [Workflow](../workflow/review-and-acceptance.md)·[LUC](../ledger-usecases/review-and-acceptance.md)·
[AUC](../analysis-usecases/review-and-acceptance.md)·[AND](../analysis-domain/review-and-acceptance.md)·
[AST](../analysis-storage/review-and-acceptance.md)·[AWR](../analysis-worker/review-and-acceptance.md)·
[APC](../analysis-persistence/sql-locks-and-acceptance.md)를 연결한다. 새 semantic 테스트 namespace는 추가하지 않는다.

## gate와 다음 작업

| gate | 이번 상세화·아직 필요한 것 |
|---|---|
| WF-G01/02·WR-G01~03 | admission outcome/retry/child intent를 저장 경계로 설명. outputs/error Run 연결·exact hash/legacy·child/Finding 지원 정책은 미채택 |
| WF-G03·WR-G04 | stable private source/read/export/BindOnce/receipt·mixed ID/FK·immutable 승격 비용·물리 모델 검증 필요 |
| WF-G04·WR-G05 | ReprocessingRun rank·전체 writer/암묵 잠금·latest/pair 정책·publication/failure/CAS/UNKNOWN의 실제 수용 필요 |
| WF-G05/06·WR-G06 | 정책/시계·고정 ACK/control·cleanup 연결. ADR-073·Analytics absence·backend late write·실측은 미확정 |
| WF-G07/08·WR-G07/08 | 실제 ingress/Worker/operator authority·Member/commit 선형화·consumer/원 receipt·DB history/backup/단일 writer 인계 필요 |

다음은 삭제/재처리 소비자 Port·typed receipt/error·조건부 SQL/제약 후보·전체 통합 리뷰다.
물리 상세화 중 제품 의미가 달라지면 Context를 먼저 수정하며 일반 후속 요청을 업무 Store/HTTP/Worker·migration 구현 전환으로 해석하지 않는다.
