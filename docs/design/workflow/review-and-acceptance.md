# Workflow source 대조·수용 연결·구현 전 조건

현재 작성/결정/실행 상태의 요약은 [설계 준비도](../../../engineering/DESIGN_READINESS.md)를 따른다.
원 source 고정 표/수용 계획은 당시 검토 범위다. WF gate는 유지하고 ADR-080/081로 이미 정해진 범위와 미결 상세를 구분한다.

상태: **문서/source 정합성 리뷰**, 2026-11-12. 새 runtime·DB·SQL·운영 데이터 감사가 아니다.
Go `8067fbf4bfd2fa2cbda96371c330dd0350820e83`, Context `d6eb79cb7b4308b21e2787c3387955476f29a78c`,
Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` 기준이다.
이 네 checkout의 추적 source는 조사 시 clean이고 원격 main과 같은 SHA다. 다른 저장소 보존 상태·실제 검사는
[작업 기록](../../../engineering/WORKFLOW_DOMAIN_USECASE_REVIEW.md)에 적는다.

## Context 근거와 적용 상태

| 고정 source | 이번에 적용한 범위 |
|---|---|
| [서비스 경계][boundary]·[ADR][decisions]·[Domain][domain] | ADR-072 소유권·Core actor 역할 대응·TR-I14~38, Workflow 자체 Aggregate 없음 |
| [Lifecycle][lifecycle]·[Persistence][persistence] | Guard/세대·scope·고정 count/checklist·접수/공개 원자성·실제 purge·backup/restore |
| [Versioning][versioning]·[Acceptance][acceptance]·[현재 API][api]·[OpenAPI][openapi] | source/target·ADR-062 logical key·immutable/완료 공개·취소·5종 type·public C/Q/Result 대조 |
| [Normalization runtime deletion][runtime] | 해당 feature의 원 Run tombstone·PENDING/ABSENT·실행 자원 부재만 적용 |
| [복합 결과 수명 DRAFT][lifetime]·[삭제 control DRAFT][control] | ADR-073·overlap/control 후보는 미채택. 근거·필요 조건으로만 연결 |

AP01~06/ADR-078·LP 후보·삭제 control·private 결과 수명은 문서 merge/정적 CI로 채택되지 않는다.
이번 Go 상세화는 정본에 새 endpoint·ACK/state/deadline·출력 선택 정책을 추가하지 않는다.

## WFR-R01~12 — 기존 구현과 목표의 차이

| ID | 실제 source에서 확인한 범위 | Workflow 판정/후속 조건 |
|---|---|---|
| WFR-R01 | [Core DeletionRequest][core-root]는 상태 전이·실제 확인 component·terminal FAILED·remediation을 분리 | 구조 참고. 새 Go Domain 구현 증거 아님. Restore는 과거 이력을 보존하고 일반 Update가 원자 저장을 우회하지 않도록 명세 |
| WFR-R02 | [Core checklist][core-checklist]는 scope에서 required components를 재구성 | 목표는 요청 당시 checklist 의미 고정. version/기존 row Restore·증거 보존을 후속 저장 설계에서 검증 |
| WFR-R03 | [DeleteBook][core-delete]는 request claim 뒤 Account/Book lock·차단·count·request/mapping 저장 | Go는 공통 request fence/carrier·Guard 뒤 semantic 비교와 양 모듈 참여 필요. 순서 차이를 실제 deadlock 재현으로 주장하지 않음 |
| WFR-R04 | [Core inventory][core-inventory]는 한 query·상태 제한 없는 scoped count. Analysis/Reprocessing runtime 부재로 count 기본 0, Revision은 단일 Session FK 경유 | 0은 미래 모듈 absence가 아님. DAG/provenance descendant·private child membership·동일 Tx Analysis 집계/coverage 필요 |
| WFR-R05 | [Core work store][core-work]의 claim Tx에서 없으면 [workset][core-workset] capture·copy task 준비, 별도 plan/finish·외부 I/O | Go lease-only claim 우선안과 구분. 요청 count/closure의 보존 증명·parent-first graph 필요 |
| WFR-R06 | [Core workset][core-workset]은 runtime/dispatch/object/Revision/Session 관계·locators·item 확인을 저장 | Root purge 전 관계/locators 보존을 참고. Session 0개/control carrier·late ID·overlap의 전체 보장을 이 source만으로 주장하지 않음 |
| WFR-R07 | [Core remediation][core-remediation]은 원 FAILED·count/provenance를 남기고 workset/item 증거를 새 request로 연결 | 같은 scope/generation의 정당 control·중복 remediation·분리된 lease/원본 audit 유지. 실패 Root 단순 재개 금지 |
| WFR-R08 | Core tradingreview source 조사에서 Reprocessing은 count/DTO/column만 보이며 실제 Reprocessing Domain/application/runtime은 없음 | 목표 5종 실행·child identity·최종 공개·취소를 기존 Core 구현 완료로 취급하지 않음 |
| WFR-R09 | [Compute Normalization 삭제][compute-delete]는 create와 같은 Run lock/tombstone·실행 process identity·부모 release를 확인 | 유효 계약으로 identity 전체 검증. 원격 host/legacy 불명확은 PENDING, Analytics로 복제 금지 |
| WFR-R10 | [Compute Analytics routes][compute-routes]·[jobs][compute-analytics]는 cancel/status/result/ACK/cleanup을 제공하지만 Normalization 동등 actual-absence/fence 계약은 없음 | Analytics job ID 없는 create UNKNOWN·late-create·실행 종료 proof가 WF-G06. cancel/TTL/404로 삭제 성공 불가 |
| WFR-R11 | Analytics [acknowledge][compute-analytics]는 원 full-body receipt 뒤 payload expiry 확인, Normalization [acknowledge][compute-normalization] 신규 ACK query에는 같은 expiry predicate가 없음 | 차이를 늦은 ACK 보장으로 쓰지 않음. 실제 HTTP/DB 만료·receipt replay·private 수명은 별도 수용 |
| WFR-R12 | Go [현재 구현][go-status]은 runtime/Runner·Account/Book 일부, Worker standby. LUC-08/AUC-10/APC-P13은 문서 설계 | 별도 Workflow engine 없이 모듈 상태·private source/최종 Tx 상세화. 물리 SQL·업무 실행 완료 주장 없음 |

위 표는 설계/source 차이이며 실제 손실·삭제 실패·deadlock·성능 문제를 재현한 보고서가 아니다.
Core/Compute 테스트 파일 존재나 과거 integration 성공을 새 Go Workflow 수용 성공으로 승계하지 않는다.

## 기존 수용 계획 연결 — 모두 실행 증거와 별개

새 semantic 테스트 namespace를 중복 생성하지 않는다. 아래 연결은 canonical Then과 기존 기술 계획을 구현 시 함께 검증할 위치다.
`FIXTURE_PLANNED`는 실제 fixture 없이 성공으로 표시하지 않는다. 문서 카드 WUC/WFR/WF-G는 AcceptanceOutcome/HTTP status가 아니다.

| 검토 흐름 | canonical Scenario / assertion | 기존 계획·카드 연결 |
|---|---|---|
| raw-only/TTL·기존 Review | TR-ACC-DELETE-001~005·009: 원본/DEK 부재·기존 Ledger/Analysis 유지·reparse 차단 | [T03-O05](../account-book-storage/control-and-overlap.md)·[IPC-A13](../importing-persistence/sql-locks-and-acceptance.md)·WUC-01/03/05 |
| 접수·중복·parent/child·request-time count | TR-ACC-DELETE-006~008·011: 정확 scope/차단·count 불변·generation 한 번 | T02-C01~05/T03-O01~04·Context DCTRL-R01~10(미채택 계획)·WUC-01/02/04 |
| 실제 runtime 부재·late create·재시작 | TR-ACC-DELETE-009/010/012/013: 완료 증거·partial failure·재생성 금지 | [AWR-A25/26](../analysis-worker/review-and-acceptance.md)·[APC-A13](../analysis-persistence/sql-locks-and-acceptance.md)·WUC-03/04 |
| shared 자원/late write·Root 이후 control | TR-ACC-DELETE-003/006/007/012/013: 다른 owner/보존 자원 격리 | [AST-A22/23](../analysis-storage/review-and-acceptance.md)·APC-A13·T02-C01~04·WUC-03 |
| backup/restore | TR-ACC-DELETE-014: quarantine·ledger replay·검증 뒤 traffic | 기존 [MIGRATION_PLAN](../../../engineering/MIGRATION_PLAN.md)·T02-C04·WUC-03; 새 restore 리허설 미실행 |
| type/source/target/lineage·실패/명시 retry | TR-ACC-REPROCESS-001~009·DELETE-005: immutable 새 child·exact compatibility·old result 유지 | [LUC 수용 계획](../ledger-usecases/review-and-acceptance.md)·[AND-A15/17/18](../analysis-domain/review-and-acceptance.md)·WUC-05/09/10/12 |
| final pair·부분 실패·UNKNOWN | TR-ACC-REPROCESS-009/010: 두 child/lineage/pointer/완료 원자성·원 성공 복구 | AST-A13~15·[APC-A11/12](../analysis-persistence/sql-locks-and-acceptance.md)·[RACK-DRAFT-01/04/07][lifetime]·WUC-11 |
| 취소/삭제 경쟁 | TR-ACC-REPROCESS-011·DELETE-010/013: 삭제/취소 선행 시 공개 금지·공개 선행 결과 유지 | AWR-A17/18/23/25·RACK-DRAFT-08/09·WUC-08/11/12 |
| private/ACK 수명·유실·종료 | TR-ACC-REPROCESS-010의 completed-only와 TR-I19/31/36 유지 | AWR-A23/24/27·APC-A12·RACK-DRAFT-01~12(미채택 계획)·WUC-09~12 |
| Query·snapshot·목록 | TR-ACC-REPROCESS-007/009/010·DELETE-011: 조회가 계산/새 세대/claim을 만들지 않음 | [AUC 계획](../analysis-usecases/review-and-acceptance.md)·T02-C05·WUC-02/06/07 |

TR-ACC-REPROCESS-012/013의 comparable trend/전체 기간 series는 기존 Analysis/별도 승인 batch 범위다.
단일 복합 Run 설계를 이유로 새 batch Workflow Aggregate·series publication/운영 migration 실행을 추가하지 않는다.

## 구현 전 잔여 조건

| gate | 소유 위치·닫을 조건 | 현재 상태 |
|---|---|---|
| WF-G01 입력/출력·접수 실패·멱등 | Context ADR-080의 owner/logical identity·request/execution·원 receipt/No-Run 원칙은 채택. exact versioned request/profile·outputs/retry 적용·ADR-082 후속 wire/registry 설계는 확정. 실제 consumer/legacy·업무 수용 확인 | 원칙 채택, 관련 wire/consumer·업무 수용은 미완료. ADR-079 전체 채택은 아님 |
| WF-G02 child 실행 binding | Context/Record/Compute: ACCEPTED Session을 재개하지 않는 child Normalization/Revision identity·원 Session/provenance·Compute wire/active uniqueness·지원 type별 계산 surface | 미구현·상세 계약 대기 |
| WF-G03 private source/물리 저장 | Go Record/Analysis: stable private/public ID·prepared read/export/grant·V2 proof·BindOnce·FK/namespace·verified incarnation·bounded 최종 공개 비용 | 기술 설계/SQL 검증 대기 |
| WF-G04 pair/공통 graph | Context의 Ledger-only/latest 동시 경합 의미·Go의 모든 writer/carrier/parent/logical fences/child Run/Dispatch/stage/ACK 잠금·CAS·UNKNOWN receipt 원자성 | 정책/물리 경합 증적 대기 |
| WF-G05 private 수명/ACK | Context ADR-073/G04·AP05의 private R2/A2 창/custody·취소/실패·retention/예산과 Go/Compute 실제 expiry/commit/receipt 경계 | private 정책/증적 대기. ADR-081 public receipt 수명 확정과 구분 |
| WF-G06 실제 삭제/control | Context Analytics remote fence/absence, 삭제 control 후보. Go T02/T03 carrier·고정 closure/checklist·shared adoption/late write·overlap/remediation·operator/restore | 미채택 후보/실제 component 증적 대기 |
| WF-G07 ingress/authority·consumer | Context Core→Go Workflow wire/operation·위임/Worker authority·Member deletion/쓰기 선형화·공개 오류/상태/progress/difference projection, AP01~06와 기존 consumer 호환성 | 미채택/미연결. 기존 ingress DRAFT 성공은 별개 |
| WF-G08 운영/인계·수용 | 명시한 구현 전환·기존 수용 계획의 실제 fixture/SQL/HTTP·전체 graph/장애/부하·latest snapshot, ID/원 receipt/hash/lineage/count·DB history/backup 복구·Core TR 단일 writer 전환 증거 | 새 업무 검증/운영 인계 미실행 |

[Context 후보 연결](../workflow-contract-review.md)에 ADR-079/WP01~04를,
[삭제 저장/Tx·checkpoint](../workflow-deletion-storage/README.md)에 WUC-01~04·고정 inventory·실행/증거·control/remediation을 상세화했다.
source 12건·기존 계획 연결이며 실제 SQL/semantic 수용은 미실행이다.
[재처리 저장/Tx·실행 단계](../workflow-reprocessing-storage/README.md)에 WUC-05/08~12·child/private source·
최종 공개/실패·UNKNOWN/ACK와 source 12건/기존 계획을 연결했다. SQL/semantic 실행은 미완료다.
[Workflow Port/SQL](../workflow-persistence/README.md)·[통합 판정](../workflow-decisions.md)에
WFP-P01~19·source 10건·WT-T01~08·기존 계획/잔여 gate를 연결했다. 실제 SQL/semantic 수용은 미실행이다.
다음은 Workflow HTTP/DTO 후보와 잔여 결정 리뷰다.
독립 기술 검토와 정책 채택을 구분하며, 일반 후속 요청만으로 업무 Store/HTTP/Worker·migration 구현을 시작하지 않는다.

[boundary]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_SERVICE_BOUNDARY.md
[decisions]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/DECISIONS.md
[domain]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/DOMAIN.md
[lifecycle]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_DATA_LIFECYCLE.md
[persistence]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_PERSISTENCE.md
[versioning]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_VERSIONING.md
[acceptance]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_ACCEPTANCE.md
[api]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_API.md
[openapi]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/openapi/core-api.yaml
[runtime]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_RUNTIME_DELETION.md
[lifetime]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md
[control]: https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_DELETION_CONTROL_REVIEW_DRAFT.md
[core-root]: https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/DeletionRequest.kt
[core-checklist]: https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/valueobject/DeletionPurgeChecklist.kt
[core-delete]: https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/book/delete/DeleteTradingBookService.kt
[core-inventory]: https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcDeletionScopeInventory.kt
[core-work]: https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingDeletionWorkStore.kt
[core-workset]: https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/DeletionWorksetRows.kt
[core-remediation]: https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingDeletionRemediationAdapter.kt
[compute-delete]: https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/normalization_deletion.py
[compute-routes]: https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/api/routes/trading_analytics_jobs.py
[compute-analytics]: https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py
[compute-normalization]: https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_review_jobs.py
[go-status]: https://github.com/refinvest-dev/trading-review-api/blob/8067fbf4bfd2fa2cbda96371c330dd0350820e83/engineering/IMPLEMENTATION_STATUS.md

## 후속 계약 후보 상태

[Context ADR-079 연결](../workflow-contract-review.md)에서 WP01~04·WR-G01~08과 14개 미실행 assertion을 구체화했다.
WF-G01의 동작 원칙/receipt·입력 정책은 ADR-080/081과 [ADR-082](../workflow-request-profile.md)의 채택 범위가 우선하며 exact profile/consumer·업무 수용은 남아 있다. WF-G02의 child 상세 계약은 미채택·미구현이다. 원 조사 SHA/source 표와 WFR 이력은 유지한다.
WF-G03~08의 private 저장/전체 graph·Ledger-only latest·수명·Analytics 부재/control·ingress/운영은 닫히지 않았다.
