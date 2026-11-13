# WFP-P13~19 — child·최종 공개·terminal control

상태: [상세 계약](README.md)의 후보. WP04·private source/FK·수명/ACK/삭제의 미채택 gate는 유지한다.

## P13 Record child intent/준비

BindRecordChild는 parent Run/업무 attempt·역할/목적·exact source/target/provenance·고정 child/dispatch ID·정책을 받는다.
같은 parent/attempt/역할의 full binding은 원 Existing으로 수렴하며 다른 child/input을 덮지 않는다.
RecordPreparedRevision은 원 intent·정확 child/Compute attempt/payload·sealed/verified incarnation·stable R2 ID/hash를 결속한다.
준비 receipt는 private metadata이며 Session ACCEPTED/createdRevision/ordinary active head·Book pointer를 변경하지 않는다.
ordinary NormalizationRun의 Session 소속 불변식을 우회하거나 child를 독립 Workflow Aggregate로 만들지 않는다.
child 목적/namespace/실제 실행 모델과 partial unique·FK는 WP04/WF-G02/03의 별도 조건이다.

## P14 Record prepared source

| 메서드 | 반환/제한 |
|---|---|
| CheckPreparedSource | exact parent/attempt·목적·owner/Book·current Guard·stable R2/인증된 incarnation의 source facts/ref |
| ReadPreparedSourcePage | 같은 source ref·검증된 section/order/page → 불변 bounded items/완전성 receipt |
| PrepareExportIntent | exact source/policy·현재 권위 → 고정 export/source descriptor intent. Storage I/O 자체는 Tx 밖 |

같은 ref를 caller가 소유했다는 사실은 접근 proof가 아니다. Record 공개 capability가 현재 목적/세대/원 준비 상태를 검증한다.
일반 published Reader에 includeStaging bool을 추가하지 않는다. R2 ID/입력 hash 필드를 공개 시 바꾸거나 public FK를 만족시키려고 조기 공개하지 않는다.
V2 supplement/zero-unit·manifest·원 ID/금액/시각/section 순서·evidence closure를 유지한다. exporter/Storage 등록/adoption은 원 intent로 복구한다.
grant는 current scope/목적·원 child/attempt·원 resource/expiry로 발급한다. raw TTL 연장·retained 분석에 Raw scope 무효화 전파를 하지 않는다.

## P15 Analysis child 접수와 P16 parent 진전

AdmitPreparedAnalysis는 Workflow의 같은 Tx에서 Record source 권위와 Analysis의 원 parent/역할/source binding을 확인한다.
private Run+Dispatch/입력 준비 intent·parent child 참조를 원자 저장한다. public AUC-01로 private R2를 가장하지 않는다.
두 입력 BindInputOnce·create/grant intent·Stage append/seal/verification은 기존 APC-P07/P09/P10/P12를 소비자 범위로 재사용한다.
반환 DTO/오류 의미가 다를 때만 변환 adapter를 둔다. 같은 능력을 Workflow 전용 복제품 Store로 추가하지 않는다.

ObservePreparedChild는 모듈의 exact immutable 준비 receipt와 parent source/target/업무 attempt를 대조해 phase ref를 저장한다.
parent orchestration claim과 child execution claim은 다르다. 모듈 준비를 끝내 child lease를 해제한 뒤에도 유효한 receipt를 사용한다.
child가 parent 업무 attempt/취소·Guard를 검증하는 것과 parent Worker의 임시 lease를 계속 소유해야 하는 것은 다르다.
ScheduleNext는 원 phase/정책·설명 가능한 effect/current status와 필요한 counter만 갱신한다. prepare/private 완료를 public child COMPLETED로 노출하지 않는다.
renewal의 row version·claim epoch/nonce·업무 attempt·Compute attempt/token/grant revision을 하나의 숫자로 합치지 않는다.

## P17 최종 공개의 참여 계약

PublishReprocessing은 Workflow Use Case의 **원자 조율**이며 모든 모듈 table을 수정하는 Workflow SQL Repository가 아니다.
같은 Tx에서 Record의 prepared publication/Book/Run·logical success와 Analysis prepared publication을 실제 outputs에 따라 호출한다.
각 모듈은 자기 rows·불변 결과/lineage·disposition/ACK를 저장하고 callback 오류가 전체 rollback을 결정한다.

| 입력 | 검증/반환 |
|---|---|
| 원 parent/업무 attempt·current claim/versions·source/target/outputs/publish·prepared receipts | 현재 Guard·지원 공개/수명 정책·같은 incarnation/hash·완전 lineage/difference·requested children만 확인 |
| 원 decision identity | Published 또는 ExactExisting의 불변 child/result/pair 결정·logical success·각 ACK decision binding. commit 전 provisional |

R2+A2·lineage/difference·허용 latest pair·parent COMPLETED/logical success·각 Outbox는 단일 commit이다.
Ledger-only/Analysis-only에서 불필요한 child를 만들지 않는다. latest 승자/기존 A1·다른 source의 A2 전환은 WF-G04이며 last-commit-wins/implicit rewind로 정하지 않는다.
최종 Tx에서 큰 payload를 재parse/검증하지 않는다. immutable namespace 승격·private/public FK·최종 제약/대량 이동 비용은 물리 gate다.

복구는 원 publication decision의 **ACK binding**을 대조한다. current ACK delivery 상태/재시도 횟수·현재 latest pair는 불변 publication 내용이 아니다.
전달 queue row가 완료/정리됐다고 원 공개가 취소되는 것은 아니다. 필요한 replay/UNKNOWN 기간 동안 decision/ack binding을 입증할 receipt를 보존한다.
delivery row 정리 정책이 아직 없으므로 없어진 row를 무조건 성공으로 보지도 않는다. proof 부족은 unresolved/복구 gate이며 실제 보존/인계 정책을 검증한다.
ExactExisting은 원 전체 binding이 맞아야 한다. 같은 result hash·한 child 상태만 보고 성공으로 만들거나 최신 pointer를 과거 값으로 되감지 않는다.
나중의 삭제로 정상 data Guard가 차단됐다고 과거 publication을 abort로 확정하지 않는다. 새 발행은 차단하되
원 decision/ACK binding을 확인하는 reconciliation은 정당한 control 권한·보존 자료로 수행한다. Root/자료가 없으면 부재를 성공/실패로 추정하지 않는다.

## P18 취소/실패와 P19 기존 control 재사용

CancelReprocessing/FinishReprocessingFailure는 원 parent/업무 attempt·현재 Guard/control·허용 terminal decision을 받는다.
parent 상태·cancel/request receipt·logical active 처리·child 새 실행/공개 차단·미공개 cleanup/effect 참조를 원자 저장한다.
publication과 같은 parent/fence/CAS로 경쟁하며 공개 승리 뒤 취소가 결과를 되돌리지 않는다. parent terminal을 외부 실제 종료로 해석하지 않는다.
UNKNOWN/send fence를 지우거나 FAILED/CANCELLED를 편의상 새 retry로 여는 범용 Update는 금지한다.

P19는 [Import P14](../importing-persistence/stage-publication-and-ack.md)·
[APC-P14/15](../analysis-persistence/stage-publication-and-lifecycle.md)와 삭제 control의 고정 Outbox/claim·BeginResourceCleanup/actual proof를 소비한다.
원 decision body/key·payload/attempt/generation/disposition을 유지해 commit 뒤 ACK를 재전송한다. prepare≠PERSISTED이며 일반 취소/실패는 새 stale 사유가 아니다.
새 custody/TTL/ACK enum·정책 수치를 만들지 않는다. Analytics actual absence/late-create fence는 Normalization 전용 proof로 대체하지 않는다.
cleanup reservation은 새 adoption·원 incarnation·shared/다른 owner/retained input을 보호한다. DB flag·refcount=0·404·TTL로 완료하지 않는다.
Root 이후에는 검증된 carrier/원 plan·control 권위로 재개하며 정상 ACTIVE 경로를 우회해 새 업무를 생성하지 않는다.
