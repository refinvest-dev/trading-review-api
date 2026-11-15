# WFP-P01~05/P10~12 — 조회·Root·request/logical 접수

상태: [상세 계약](README.md)의 후보. 제품 의미는 Context이며 WP01~03의 정확 schema/hash/consumer는 미채택이다.

## P01/P10 Reader와 P02 command Store

| 능력 | 입력/반환 | 계약 |
|---|---|---|
| DeletionReader.GetByID | 검증 owner/request ID → 원 count/provenance·checklist/component·상태/시각/failure View | Root 존재/ACTIVE를 요구하지 않음. 현재 인증/operation은 필요 |
| ReprocessingReader.GetByID/ListByBookID | owner/Run 또는 Book/page → scoped View/Page | 현재 Guard·visibility·parent/items/total 일관. private child 링크를 공개 completed 결과로 노출하지 않음 |
| Record command Load | owner/typed ID·해당 control/lock 문맥 → bounded Snapshot→Restore Root | 모듈 내부 전용. Workflow/외부 Query에 Aggregate 반환 금지 |
| 제한된 Update | Root/expected state/version·현재 권위 → newVersion receipt | 작은 비terminal metadata만. Admission/BindOnce/terminal/claim/Outbox 우회 금지 |

status GET은 claim/repair/cancel/Compute poll을 수행하지 않는다. owned request status와 정상 resource 410/foreign 404는 다른 경계다.
복수 Reader/모듈 합성은 같은 짧은 bound read snapshot·공통 parent 보호와 관련 writer의 참여 조건을 검증한다.
count/items를 다른 시점에 읽어 0/빈 목록으로 보정하지 않는다. public page 정책/정렬은 기존 계약대로이며 새 cursor/size cap을 추가하지 않는다.
원 ID/시각/hash·NULL/0/false·legacy provenance는 lossless하게 복원한다. version overflow·저장 손상을 사용자 400/404로 바꾸지 않는다.

## P03 namespace fence와 semantic claim

AcquireRequestFence는 기존 owner+operation+key namespace를 직렬화한다. Book/source/outputs를 namespace에 추가하지 않는다.
CompareRequestClaim은 현재 operation의 Guard 뒤 원 request 의미·최초 resolved pin·full binding·원 response-kind/Run mapping을 판정한다.
CompleteRequestClaim은 같은 business Tx의 확정할 decision ref에 mapping을 결속한다. 앞선 별도 Tx에서 public 예약만 commit하지 않는다.
committed read-only replay/status와 신규 mutation의 fence 경로를 구분한다. 기존 Claim API가 저장+비교를 합쳤다고 Guard 앞으로 그대로 옮기지 않는다.
mapping 부재/NULL·typed resource 미완성은 rollback 확정/0 ID Replay가 아니다. 원 fence/권위 DB에서 해소한다.
raw 부재/현재 registry unavailable 같은 신규 실행 eligibility와 원 receipt 조회에 필요한 현재 접근 권위를 혼동하지 않는다.
정확 replay 정책은 채택 profile을 따르며 known receipt를 새로운 current/default/실패로 덮지 않는다.

## P04 inventory와 P05 삭제 접수

| 메서드 | 원자 입력/반환 |
|---|---|
| CaptureScopeInventory | exact owner/target/scope·현재 parent/Guard → 일곱 count·snapshot origin·정의가 고정된 checklist·복구 가능한 closure ref |
| Analysis 영향 inventory | 같은 Tx/해당 scope → logical count·private/기존 실행/derived cleanup coverage ref. 정상 read 필터 재사용 금지 |
| BindClosureBatch/ReadClosurePage | 고정 closure·page/incarnation·ordered items/fingerprint → batch receipt/동일 immutable page |
| AdmitDeletion | 원 command·검증한 inventory/Analysis 영향 → 차단/세대/tombstone·요청/checklist/원 count·intent/mapping·실행 참조 |

Workflow는 Analysis 공개 능력의 exact owner/scope/coverage를 확인해 Record가 소비할 불변 facts로 매핑한다.
임의 DTO/0 count를 전달하는 것으로 proof가 되지 않는다. module binding/current 검증·공통 fence의 원자성을 함께 강제한다.
Record adapter가 Analysis 테이블을 직접 count하지 않는다. Analysis가 아직 구현되지 않았다는 이유로 0/NOT_APPLICABLE을 반환하지 않는다.
private Revision/Run은 논리 ID로 세고 stage chunks/NormalizationRun을 Analysis count로 합산하지 않는다. 정확 private membership은 정본/물리 gate다.
같은 fence 아래 count와 closure 복구 근거를 보존한다. 상세 capture를 나누면 그 참조가 다른 purge/TTL보다 먼저 소실되지 않는 증명이 필요하다.
Admit 일부 단계/양 모듈 intent·mapping 실패는 전체 rollback이다. standalone Request Insert와 후속 최초 capture를 조합해 원자 접수라고 하지 않는다.

## P11 재처리 admission outcome

AdmitReprocessing은 원 source/target/type·정책/의도와 원 request/logical/full binding을 받는다.
정상 신규는 Run+Dispatch/child 계획 ref+mapping, exact active/success는 원 receipt/Run에 결속한다.
채택 시 WP02의 business rejection은 FAILED Run+실패 decision/원 mapping·응답 의미를 Dispatch 없이 원자 기록한다.
반환 후보는 Accepted/ExactExisting/RecordedRejection의 **업무 outcome**이다. 상태/header를 Domain/App outcome에 넣지 않는다.
원 error semantics/code·contract profile을 기록하고 inbound가 원 202 또는 동기 410/422 의미를 재현한다.

durable rejection은 callback의 정상 decision으로 commit하고 commit 이후 safe business 오류로 변환한다.
실제 Guard/identity/저장 오류는 rollback하며 미확인 commit을 확정 rejection으로 응답하지 않는다.
Workflow가 각 source capability를 호출하고 facts를 매핑한다. Record.Admit에 Analysis interface/Root를 전달하지 않는다.
malformed/foreign/현재 접근 거절에는 새 Run/Dispatch를 만들지 않는다. 원 실패 Run 연결 wire는 WF-G01/07에서 별도 채택한다.

## P12 logical 관계와 explicit retry

CompareLogicalBinding은 **원 canonical hash** 아래 active/success와 exact source/outputs/config/publish·원 정책을 비교한다.
ownerId/ownerScope·nullable projection/vector 차이를 SQL 편의로 수정하지 않는다. 다른 binding이면 승인된 conflict이며 같은 hash의 다른 Revision을 재라벨하지 않는다.
실패 parent의 새 explicit retry는 채택된 WP03 request·새 key·같은 full binding/원 FAILED·이전 create/발행 effect·current Guard를 확인한다.
logical fence 아래 새 Run/업무 attempt/retryOf·단일 successor·원 mapping/dispatch 관계를 원자 저장한다. 원 FAILED/mapping은 불변이다.
UNKNOWN/CANCELLED·영구 source 부재와 Worker 재claim을 자동 새 attempt로 바꾸지 않는다. FAILED만으로 원격 실행이 종료됐다고 하지 않는다.
내부 logical 저장을 일반 Update로 노출하거나 success를 마지막 Run에 덮는 upsert를 만들지 않는다.

## ADR-081 이후 예약 전환·해제 참여

[receipt 저장 설계](../workflow-receipt-storage/README.md)에서 P03/P11/P12와 삭제 P06~09의 연결을 상세화한다.
public admission의 새 claim과 Worker의 기존 예약 잠금은 다르다. 전환 Worker가 missing key에 신규 빈 slot을 만드는 동작은 허용하지 않는다.
현재 Guard 뒤 원 admission 비교를 유지하며 live 표현인 원 scope가 이미 삭제됐다면 다른 Book으로 같은 key를 재결속할 수 없다.
최소 원장/진단 제거·예약 유지/최소 차단 전환·DB checkpoint는 같은 실제 Tx다. 일반 Update/Save가 이 경계를 우회하지 않는다.
key-first 전환/해제와 slot incarnation·현재 claim/version/control anchor 검증은 [Tx 상세](../workflow-receipt-storage/transactions-and-retirement.md)를 따른다.
Reader는 현재 승인 committed View만 읽으며 marker를 원 receipt로 투영하지 않는다. missing/NULL/CAS0·UNKNOWN은 정상 신규접수/Replay로 숨기지 않는다.
