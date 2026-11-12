# Workflow Command/Query/Result·참여 capability

상태: [상세 설계 검토안](README.md). WUC는 Go 설계 카드 ID이며 새 canonical Acceptance ID/API operation이 아니다.
이름은 실제 소비자 중심의 후보로, interface·package·Worker를 지금 생성하지 않는다.
`Execute(ctx, Command/Query) (Result, error)`와 [입출력 경계](../../architecture/28-usecase-api-boundaries.md)를 따른다.

## 공통 입력·Result·Tx 규칙

public actor는 service 인증 AND 서명 위임/현재 authority 검증 결과에서 공급한다. body owner를 신뢰하지 않는다.
Worker는 승인된 durable owner/scope·원 Run/attempt·현재 Guard/claim을 사용하며 JWT/HTTP request Context를 저장하지 않는다.
public request key, ADR-062 logical key, Compute create/grant/ACK key를 하나의 필드로 재사용하지 않는다.

Result는 immutable View/receipt·접수/기존 결과 의미다. HTTP status/header·mutable Domain·raw driver/SDK error는 넣지 않는다.
commit 전 참여 receipt는 provisional이고 UNKNOWN은 성공 Result가 아니다. Reader는 순수 조회, command용 Load는 Store다.
교차 원자 단계는 Workflow Tx 함수, 모듈 단독 준비 단계는 해당 모듈 Application의 짧은 Tx가 소유한다.
참여 capability는 같은 실제 Tx에 bind되며 callback 종료 뒤 재사용·pool fallback·중첩 Runner·독립 commit을 거절한다.

## 삭제 카드 WUC-01~04

| ID / caller | C/Q의 업무 입력 후보 | Result | 참여 능력 / Tx owner |
|---|---|---|---|
| WUC-01 RequestDeletion / public owner·승인된 Member cascade | 각 command의 target ID·기존 operation/key·검증 actor. raw/Session/Book/Account를 임의 client scope enum 하나로 개방하지 않음 | DeletionAdmissionResult: 원 DeletionRequestView·접수/동일 요청 의미. purge 완료 아님 | Record admission/Guard/inventory/control·Analysis 영향 inventory/block intent / Workflow |
| WUC-02 GetDeletionRequest / 전 owner | requestID·검증 actor | DeletionStatusResult: target/scope·state·일곱 원 count/provenance·component status·backup due·safe failure/retryability·시각 | Record owner-filtered DeletionReader / read snapshot |
| WUC-03 AdvanceDeletion / Worker | 원 request/control·current claim epoch/nonce·expected version·bounded item/receipt | 진행/정상 Pending·필요 due·terminal 또는 typed 오류. Pending은 dependency 오류가 아님 | Record plan/checkpoint/finish·Analysis cleanup·각 모듈 외부 purger / Workflow 단계 Tx |
| WUC-04 RemediateDeletion / 승인 operator | failed requestID·검증 운영 actor/복구 근거·새 request identity | 새 remediation/기존 remediation View와 원본 관계 | Record failed/control/coverage·필요 Analysis checkpoint 참여 / Workflow |

WUC-01은 기존 DeleteAccount/Book·Import DeleteSession/Artifact 카드의 **교차 조율 상세화**다. 새 중복 public 기능이 아니다.
새 접수는 [삭제 Tx](deletion.md)의 공통 fence/Guard 뒤 count·closure/checklist·차단·양 모듈 intent·mapping을 함께 commit한다.
committed same-key DELETE replay는 현재 인증/operation 권한과 원 owner-filtered request를 읽고 세대/claim을 만들지 않는다.
mapping 부재/불완전은 이전 rollback 확정이 아니며 신규 경로에서는 namespace/fence를 다시 검증한다.

WUC-02는 Root purge 뒤에도 정당 request owner가 상태를 읽을 수 있다. 원 count/FAILED·remediation 연결은 보존한다.
component 상태·primary/object/runtime/backup projection은 verified checkpoint에서 만들고 상세 locator/lease/token을 내보내지 않는다.
다른 caller는 존재를 숨긴다. 정상 resource의 owner 410/외부 404·tombstone 보관 종료 뒤 404와 request status를 혼동하지 않는다.

WUC-03은 claim Tx commit→parent-first plan Tx→Tx 밖 외부 purge→fresh finish Tx다. item 성공을 저장한 뒤 같은 항목을 새로 만들지 않는다.
UNKNOWN/stale lease/미확인 component는 완료가 아니며 실제 부재·SLA/예산 소진을 [삭제 규칙](deletion.md)에 따라 반영한다.
WUC-04는 원 FAILED를 되돌리지 않는다. scope/generation·count/provenance·잔여 증거를 검증하고 새 ID/원 관계를 원자 저장한다.
운영 인증/권한은 public 사용자 취소나 arbitrary operator flag로 대체하지 않는다. 새 remediation HTTP endpoint는 추가하지 않는다.

## 재처리 접수·조회·취소 WUC-05~08

| ID / caller | C/Q의 업무 입력 후보·출처 | Result | 참여 능력 / Tx owner |
|---|---|---|---|
| WUC-05 RequestReprocessing / owner | BookID(path), sourceRevisionID/optional sourceAnalysisID·type·targetVersionSet·reasonCode·optional analysisConfig·publishAsLatest(body), key(header)·actor | ReprocessingAdmissionResult: 신규/기존 RunView·현재 상태/실패·완료 child 참조 | Record Guard/source/logical admission·필요 Analysis source-result/compatibility / Workflow |
| WUC-06 GetReprocessing / owner | RunID(path)·actor | ReprocessingStatusResult: source/target/type·availability·status/progress·lineage/retryOf·공개 child IDs·difference/failure·시각 | Record RunReader·필요 Analysis immutable summary / coherent read |
| WUC-07 ListReprocessing / owner | BookID(path)·page/size(query)·actor | ReprocessingPageResult: bounded items·page/size/total | Record scoped Reader / 같은 snapshot의 parent/Guard·items/total |
| WUC-08 CancelReprocessing / owner | RunID(path)·key(header)·actor. body 없음 | ReprocessingCancellationResult: 취소 decision/기존 terminal RunView. 프로세스 종료·purge 완료 아님 | Record cancel/Guard/logical claim·Analysis child block/cleanup intent / Workflow |

WUC-05는 request namespace fence→carrier/parent→현재 Guard/semantic 비교→필요 logical fence→Run/Dispatch 순서를 따른다.
source/target 원 pin과 public mapping을 같은 접수 Tx에 저장한다. source/result 조회·compatibility가 교차하면 같은 Tx의
공개 capability로 검증하고 registry/Storage/Compute HTTP는 Tx 밖이다. phase-aware validation·실패 Run과 즉시 거절의
구분·requested output 표현은 [WF-G01](review-and-acceptance.md#구현-전-잔여-조건)에 남긴다.
미채택 AP01의 Analysis key/재접수 정책을 Reprocessing에 자동 적용하지 않는다. ADR-062 고유 logical identity가 우선이다.

WUC-06/07은 계산/입력 준비·claim·latest 전환을 일으키지 않는다. status는 RUNNING 중 private 진행을 설명할 수 있지만
created child IDs/일반 result 링크는 최종 공개 decision에 따른다. private target을 public child로 노출하지 않는다.
Record/Analysis 합성 시 현재 Guard와 동일 source-target snapshot을 유지하고 result가 아직 없음을 0/default/hash 추정으로 보정하지 않는다.
read page 안정 보조 정렬은 필요하지만 새 public sort/cursor를 만들지 않는다. 현재 page 기본 20/최대 100을 따른다.

WUC-08은 취소와 publication의 원자 CAS 승자를 따른다. 취소가 먼저면 child 실행/공개 차단·cleanup intent와 Run CANCELLED를
같은 Tx로 기록하고 외부 cancel은 commit 뒤 요청한다. 이미 COMPLETED/FAILED/CANCELLED면 그 terminal Run을 반환한다.
같은 key 재전송에 새 cancel token·세대·새 Run을 만들지 않는다. cancel/finish의 logical claim 해제와 unresolved 외부 작업의
재생성 방지 조건은 저장/Worker 설계에서 검증한다. browser abort·Compute cancel 202는 이 decision을 대신하지 않는다.

## 내부 준비·발행·실패 WUC-09~12

| ID / caller | Command 후보 | Result | 참여 능력 / Tx owner |
|---|---|---|---|
| WUC-09 PrepareRecordChild / Record Worker·Workflow | reprocessing/attempt·source-target/pin·current claim/control·exact descriptor/stage incarnation | PreparedRevisionReceipt: private R2/검증 proof·유효성 참조, 공개 성공 아님 | Record child intent·verified stage·prepared source / Record 단계 Tx; 필요 교차 intent는 Workflow Tx |
| WUC-10 PrepareAnalysisChild / Analysis Worker·Workflow | 같은 reprocessing/attempt·Record private source ref·A2/input/version/config·current claim·exact verified stage | PreparedAnalysisReceipt: private A2의 원 binding/검증 proof | Record prepared source/Guard + Analysis private child admit / Workflow child 접수 Tx; input BindOnce/stage / Analysis 단계 Tx |
| WUC-11 PublishReprocessing / Workflow | 원 Run/logical/attempt·requested outputs/publish 의도·R2/A2 verified receipts·source-target/hash/lineage·current claim/expected versions | ReprocessingPublicationResult: Published/ExactExisting·공개 child/pair·원 decision receipt | Record LUC-08/pointers/Run completion·Analysis AUC-10·각 disposition/ACK / Workflow final Tx |
| WUC-12 FinishReprocessingFailure / Worker·Workflow | 원 Run/attempt/claim·승인 safe failure/취소·기존 child/intent/UNKNOWN 상태 | 실패/기존 terminal receipt와 cleanup refs. 외부 actual absence 완료는 별도 | Record failure/logical claim/cleanup·Analysis block/cleanup / Workflow |

WUC-09/10은 sealed exact stage·독립 검증·once-only binding을 따른다. Record child 생성은 원 ACCEPTED Session 상태를
재사용하지 않고 Analysis private 입력은 일반 published source를 가장하지 않는다. private source/child wire·FK는 WF-G02/03이다.
stage receipt를 저장하는 Tx 동안 bytes 수신/Compute 호출을 수행하지 않는다. stage metadata와 Object가 불일치하면 발행 불가다.

WUC-11의 Requested R2+A2는 한 실제 Tx에서 두 공개 binding·Run/logical success·lineage/difference·선택 latest pair·
각 ACK Outbox를 저장한다. Ledger-only/Analysis-only는 요청 산출물만 생성하며 pointer pair 불변식을 지킨다(WF-G04).
중간 receipt·부분 성공을 반환하지 않는다. DB UNKNOWN은 원 decision 복구 전 WUC-12로 실패 처리하지 않는다.
WUC-12도 일반 Update로 terminal 상태만 저장하지 않는다. 원 active claim/child 차단·미공개 정리 intent가 함께 필요하다.
cleanup 자체는 module-owned component checkpoint로 재개하며 타 모듈 SQL·Compute table을 직접 삭제하지 않는다.

## 작은 capability와 Tx 조립

| 제공자 | Workflow 소비 능력 후보 | 정확한 의미 |
|---|---|---|
| Record | DeletionAdmission / DeletionControl / DeletionReader | 접수 원자 단위, Root 이후 검증된 plan/receipt·remediation, 순수 상태 조회를 분리 |
| Record | ReprocessingAdmission / ReprocessingControl / ReprocessingReader | 원 source/target/logical identity·실행/terminal checkpoint·Query |
| Record | PreparedSource / PreparedRevisionPublication / BookPublication | 제한된 private read·최종 R2 참여·Record 소유 pair/Run 완료 |
| Analysis | DeletionInventory / AnalysisControl | 같은 fence 아래 영향 logical count/closure·차단·자기 소유 purge/actual-absence checkpoint |
| Analysis | PreparedAnalysis / PreparedAnalysisPublication | 원 R2에 고정한 private A2 준비·최종 같은 Tx 공개 |
| 각 모듈 | ACK delivery / resource cleanup | 원 decision의 outbox·claim/actual absence. 계산/발행 재실행과 분리 |

위 능력을 하나의 WorkflowRepository/UoW/Facade로 강제하지 않는다. 같은 DTO 의미의 provider contract면 직접 주입,
실제 소비 subset이면 작은 interface로 좁히고 단일 작업이면 함수 주입을 허용한다. 변환이 필요할 때만 adapter를 둔다.
bootstrap은 module.go 공개 조립을 통해 Record→Analysis→Workflow로 연결하며 Workflow는 root handle·기술 Scope를 받지 않는다.
공통 carrier/parent→필요 logical fences→Run→Dispatch→stage/ACK/resources의 상대 순서와 다중 scope 순서는 전체 SQL로 검증한다.

## 현재 public API 매핑과 내부 wire 공백

| 카드 | 현재 Web→Core surface | adapter 책임/미해결 |
|---|---|---|
| WUC-01 | DELETE /trading-source-artifacts/{artifactId}, /trading-import-sessions/{importSessionId}, /trading-books/{tradingBookId}, /trading-accounts/{tradingAccountId} → 202 DeletionRequest | path/header·CSRF/인증→각 Command. Member cascade는 Core 소유 별도 조율 |
| WUC-02 | GET /trading-deletion-requests/{deletionRequestId} → 200 | 원 count/snapshotStatus·4개 component projection·backup·nullable 시각/failure를 현재 schema로 변환 |
| WUC-05/07 | POST/GET /trading-books/{tradingBookId}/reprocessing-runs → 202 / 200 page | targetVersionSet/reason/config/publish default·page size는 OpenAPI. caller가 정의한 owner/attempt 받지 않음 |
| WUC-06 | GET /trading-reprocessing-runs/{reprocessingRunId} → 200 | progressStage·lineage·optional child/retryOf/difference/failure·시각의 null/부재 보존 |
| WUC-08 | POST /trading-reprocessing-runs/{reprocessingRunId}/cancellation → 202 | body 없음·기존 terminal 반환 포함. 프로세스 actual absence 의미 없음 |
| WUC-03/04/09~12 | 내부 실행·운영 능력 | 새 public Publish/Purge/Remediate endpoint 없음 |

API req/res↔C/Q/Result↔Domain/View는 별도다. 금액/ID는 float64를 거치지 않고 wire 문자열 ID·기존 opaque ID를 보존한다.
Deletion requestedScope/targetID와 internal locator를 혼동하지 않는다. 새 field/status/error를 Go DTO에서 먼저 추가하지 않는다.
현재 public 표는 Core→Go internal wire가 아니다. Account/Book·Import·Analysis DRAFT를 Workflow ingress로 확장했다고
간주하지 않으며 내부 route/operation registry·service/위임 scope·error taxonomy/중계는 Context 선행 검토 대상이다(WF-G07).

## 오류·취소·시간의 공통 처리

| 내부 의미 | 처리 기준 |
|---|---|
| invalid input / unsupported target/source | 순수 입력 오류·compatibility와 durable failed Run을 구분. 현재 400/422/Run failure 의미 대조 |
| absent / foreign / deleted | foreign 존재 숨김·정당 owner의 삭제 응답·전 owner request 상태 구분. operation별 현재 OpenAPI 응답 누락은 Context 후보 |
| key/payload / logical / lineage/hash conflict | exact identity 충돌·semantic 차이·저장 손상을 분리. 새 key/보정/default로 우회 금지 |
| stale claim/version / scope blocked | 현재 권위/epoch/row version 재검증. 무조건 version conflict·성공 NO_OP로 축약 금지 |
| dependency / known abort / UNKNOWN | bounded retry 또는 원 effect 조정. 원 driver/SDK를 public Wrap/Join/Unwrap chain에 노출하지 않음 |

safe error→ErrorResponse/status/header는 HTTP adapter가 소유하며 err.Error()를 공개하지 않는다.
request timeout·I/O timeout·Go lease·Compute attempt/cutoff·payload/grant/ACK expiry·cleanup/drain은 다른 시계다.
원 시각/누적 budget을 재시작으로 늘리지 않고 외부 I/O/stream Close·goroutine join 책임을 명시한다.
각 카드의 canonical Scenario/기존 계획 연결은 [수용 표](review-and-acceptance.md)에 있으며 모두 실제 실행과 구분한다.
