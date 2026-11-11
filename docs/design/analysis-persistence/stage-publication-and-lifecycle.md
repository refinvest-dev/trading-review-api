# APC-P12~15 — Stage·publication·ACK·control

상태: [상세 계약](README.md)의 후보. 원 [AW07~11](../analysis-worker/README.md)과 disposition/삭제 정본을 유지한다.

## APC-P12 StageStore

| 메서드 | 입력/반환 | 조건 |
|---|---|---|
| OpenStage | 원 Run/job/attempt/generation·descriptor/pins·current claim → stage ref/incarnation | 같은 descriptor의 원 stage를 복구. 다른 payload를 덮지 않음 |
| AppendBatch | stage ref·current claim·section/batch ID·ordered bounded items/digest → BatchReceipt | 같은 Tx에서 stage lock·exact fingerprint/개수·items/checkpoint 저장 |
| SealStage | stage ref·expected stage version·section/content manifest → SealReceipt | append 종료·원 descriptor/전체 section 집합·고정 incarnation |
| ReadSealedSectionPage | sealed ref·section·검증 cursor/size → 불변 bounded items/next | 정확 order/완전성·current 접근 또는 정당 control. mutable stage 조회 금지 |
| MarkVerified | 같은 SealReceipt·독립 hash/schema/source closure proof·검증기/spec ref → VerifiedStageReceipt | 현재 claim·exact seal/root digest·Run/source/pins를 결속 |

batch identity는 `(stage incarnation, section, batch ID)`, item identity는 그 stage/section의 원 item ID다.
retry는 기존 batch의 fingerprint·ordered items·개수가 모두 같으면 원 Existing receipt만 반환한다. 충돌한 batch ID에 다른 items를 merge/upsert하지 않는다.
parent/Run/Dispatch→stage→batch/item 순서로 잠그고 일부 insert 후 실패하면 checkpoint까지 rollback한다.
seal 뒤 신규 append/교체는 거절한다. 이미 있던 exact batch의 읽기 replay를 허용하더라도 current 권위/claim·원 receipt를 검증하고 count는 증가시키지 않는다.

Seal은 검증 성공이 아니다. 독립 검증은 Tx 밖의 immutable sealed read/spool에서 수행하며 MarkVerified가 그 exact incarnation에만 proof를 결속한다.
counts·bool VALIDATED·같은 RunID만으로 검증됐다고 하지 않는다. 원 6 section·3 typed Metric·Finding=[]·section/metric/result/evidence hash와 closure를 확인한다.
검증기 receipt와 hash가 가리키는 rows/Object가 이후 바뀌지 않도록 write path·권한·제약을 설계하고 일반 Query에서 stage를 숨긴다.
stage history는 Run 하나에 여러 실패 incarnation을 가질 수 있다. Run ID PK만으로 옛 stage를 overwrite하는 방식은 사용하지 않는다.

## APC-P13 PublicationStore.Publish/PublishPrepared

Publish 입력은 원 Run/job/attempt/claim·complete source/input/config/version/result pair·VerifiedStageReceipt·원 publish 의도다.
반환은 exact Published/Existing 또는 승인된 stale 폐기 receipt이며 callback 안에서는 provisional이다.
같은 Tx에 다음 원자 단위를 포함한다.

```text
Record current Guard/source·필요 parent 권위
 -> 원 logical success/Run/Dispatch·verified stage 결속
 -> 불변 result/완전 section·selection index의 공개 binding
 -> Run COMPLETED/result fields·dispatch disposition·logical success binding
 -> Record 소유의 허용된 Book pointer
 -> 같은 decision의 고정 ACK Outbox -> COMMIT
```

actual lock은 이 업무 순서를 그대로 SQL로 번역하지 않고 [잠금 graph](sql-locks-and-acceptance.md)의 선점 순서를 따른다.
부분 DML·pointer/ACK CAS 실패를 정상 false로 반환하지 않는다. 다른 source/attempt의 같은 hash를 Existing으로 인정하지 않는다.
commit UNKNOWN은 원 success/receipt/fence로 해소하고 새 result handle·재발행·ACK 중복을 만들지 않는다.
발행 시 큰 stage를 복사/재parse하는 대신 sealed immutable namespace의 공개 metadata를 바꾸는 방식을 우선 검토한다.

PublishPrepared는 Workflow/attempt/source-target pair와 private source/stage proof를 받는 **별도 참여 능력**이다.
일반 published-only 검사를 bool로 끄지 않고, caller의 같은 Tx에 참여하며 자체 Begin/Commit하지 않는다.
R2+A2·lineage/pair·재처리 완료·각 outbox는 최종 Workflow commit에서만 공개된다. 준비 receipt는 ACK/PERSISTED가 아니다.
같은 Tx의 Record 성공 뒤 Analysis 실패는 R1/A1 유지이며 UNKNOWN은 이전/새 pair 전체를 원 receipt로 복구한다.

private R2는 일반 published-only Record FK 대상이 준비 중 아직 없을 수 있다. stage를 그 public row에 조기 FK 연결해 private 입력을 거절하거나
R2를 먼저 공개해서 FK를 만족시키지 않는다. stable private/public source identity·공유 immutable namespace/FK 적용 시점은 Record 물리 설계와 함께 검증한다.
분리 table 간 대형 이동/최종 constraint 검사 비용이 필요하면 짧은 최종 Tx 목표를 충족하는지 별도 gate다. metadata publish만으로 해결됐다고 주장하지 않는다.

## APC-P14 ACK Outbox

enqueue는 별도 public 메서드가 아니라 publication/승인 stale decision의 원자 저장 일부다.
outbox는 원 ackId/key·job/Run/payload/transport SHA·terminal result hash·attempt/generation·disposition/필요 stale proof와 고정 body/fingerprint를 가진다.
전송마다 시각·disposition·body를 재생성하지 않고 claim/lease·attempt count·nextDue·전송 결과만 조건부 변경한다.
ClaimAck는 자기 queue-only Tx, RecordAckOutcome은 원 decision receipt·current claim/control 아래 delivery 결과를 저장한다.
후속 Book 삭제가 있었어도 이미 commit된 PERSISTED를 stale로 바꾸지 않는다.

204 뒤 crash는 같은 ACK 재전송, 원 expiresAt 뒤 정본 조건의 404/410은 ACK_RESOURCE_EXPIRED 종료다.
expiry 전 404·409는 incident다. local FAILED/취소만으로 새로운 Analytics staleReason을 만들지 않는다.
정당한 ACK/control을 Root ACTIVE에 묶어 삭제 뒤 영구 정지시키거나, ACK 완료를 runtime 전체 부재로 해석하지 않는다.

## APC-P15 lifecycle/control·공유 자원

| 메서드 | 입력/결과와 권위 |
|---|---|
| RecordControlIntent | Record/Workflow의 정확 request·scope/generation·원 Run/source/target closure → Analysis 실행 차단/취소·cleanup 의도 |
| ClaimCleanup | due component·새 claim → 작은 control 작업. 같은 Tx에서 parent를 역으로 기다리지 않음 |
| BeginResourceCleanup | current control/claim·resource incarnation·채택/active write proof → 새 adoption을 차단한 cleanup reservation |
| PurgeOwnedBatch | 정당 control·정확 대상/범위·bounded limit·checkpoint → Analysis 소유 DB 데이터의 조건부 purge |
| RecordComponentAbsence | 원 request/scope/generation·claim/version·실제 component proof → 해당 component 확인/미확인 checkpoint |
| FinalizeResourceCleanup | 원 reservation·actual absence·현재 참조/외부 write 복구 상태 → 자원 정리 receipt |

resource의 삭제 fence와 P07 adoption을 같은 resource identity/잠금으로 직렬화한다. ref count=0 조회 후 lock 없이 Object를 삭제하지 않는다.
BeginResourceCleanup은 shared adoption·active workspace/UNKNOWN write를 확인하고 새 채택/재생성을 차단한 뒤 commit한다.
외부 삭제/부재 확인은 Tx 밖에서 수행하고 같은 reservation/incarnation/control로 완료를 기록한다.
기존 외부 write의 늦은 효과·Storage 조건부 version·worker 종료/실제 부재는 실제 adapter에서 입증해야 한다. DB 표시만으로 파일 재생성이 불가능해진 것은 아니다.
해소되지 않은 adoption/write UNKNOWN은 완료가 아니며 다른 Run/허용된 공유 scope의 자원을 지우지 않는다.

PurgeOwnedBatch는 Record table·Compute runtime table을 직접 삭제하지 않는다. Record가 제공한 삭제 closure/count/checklist와 정당 control을 사용한다.
Root purge 뒤 필요한 최소 owner/control carrier/request·ACK receipt의 보관/접근은 정본을 따르고 Root FK cascade로 일괄 소멸시키지 않는다.
Raw-only는 retained Ledger/Analysis를 보존한다. Session/Book 범위·source generation/현재 삭제 scope generation을 섞지 않는다.

Analytics의 job ID 없는 create UNKNOWN 삭제 fence·실행 자원 actual absence는 아직 유효한 원격 계약이 없다.
Normalization 전용 ABSENT response·cancel 202·404/TTL을 대체 proof로 받아들여 전체 COMPLETED를 만들지 않는다.
검증기/remote proof의 타입을 이름 지었다는 사실이 실제 검증 구현이나 새 Analytics deletion endpoint를 만든 것은 아니다.
