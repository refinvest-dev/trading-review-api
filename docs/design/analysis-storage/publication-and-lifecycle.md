# Analysis stage·발행·ACK·삭제

상태: [저장 설계](README.md)의 후보. [AUC-09/10](../analysis-usecases/publication.md)과 정본의 수신·hash·ACK를 따른다.
HTTP publish/cancel endpoint·새 public 상태·새 ACK disposition은 추가하지 않는다.

## 수신 stage와 불변 결과

| 단계 | 저장/검증 계약 | 공개 여부 |
|---|---|---|
| 수신 intent | Run/job/attempt/generation·descriptor/media/encoding/size/SHA·원 input/version/config/result pair·stage incarnation | 비공개 |
| bounded append | 실제 수신 bytes/행·section identity·ordinal·chunk/checkpoint를 현재 claim에 결속 | 비공개. checkpoint는 검증 완료가 아님 |
| SealStage | exact descriptor/section set·개수와 내용 목록을 고정, 이후 append/교체 금지 | 비공개 |
| 독립 검증 | 같은 sealed incarnation의 원 bytes/hash·schema/정확 section/Metric·각 digest/identity·근거 closure | 비공개 |
| MarkVerified | 검증기/spec version·원 source/pins·sealed content manifest/검증 receipt를 원자 결속 | 여전히 비공개 |
| Publication | current Guard/claim/pin/receipt·full-binding uniqueness·Run/result/pointer/ACK 결정 | 일반 발행 또는 최종 Workflow commit에서만 공개 |

구현용 stage status/receipt 타입은 내부 설계다. 단순 VALIDATED bool·일부 row 개수·Compute 선언 count를 proof로 사용하지 않는다.
append/Seal/검증 기록은 stale Worker·실패한 transaction을 fence하고 VERIFIED 뒤 bytes/row를 바꿀 수 없어야 한다.
검증 대상은 정확히 OUTCOME_CLASSIFICATIONS/OBSERVATIONS/METRICS/RELATIONS/EVIDENCE_MEMBERSHIPS/FINDINGS 여섯 section,
원 세 Metric/metricHash·disabled Finding=[]·memberships/relation/source 참조·동일 input/config/전체 VersionSet와 원 result/evidence hash다.
Go가 Metric 계산을 다시 하거나 값/hash에 보정 필드를 추가하지 않는다. 원 payload와 public wrapper는 다른 모델이다.

wire V1은 negotiated cap 아래 SINGLE_RESOURCE다. bounded spool/section ingestion은 새 Compute chunk/range/pagination wire가 아니다.
DB stage append의 작은 Tx와 Storage 작업을 분리하고 최종 Tx에서 대형 다운로드·JSON 전체 재파싱·외부 hash fetch를 하지 않는다.
발행은 sealed immutable namespace/descriptor를 원자적으로 공개해 전체 rows를 최종 Tx에서 복사하지 않는 우선안이다.
실제 table/partition/Object 배치·참조 무결성·index·검증 receipt 위변조 방지는 SQL/물리 설계에서 확정한다.

## PublicationStore의 원자 단위

일반 발행의 Tx owner는 Analysis다. 같은 Tx에서 Record 공개 참여 capability가 owner/현재 data Guard·source Revision과
Book latest pointer를 확인/갱신하고, Analysis는 다음을 한 원자 단위로 저장한다.

1. 원 Run/attempt/claim·source/input/config/version/result pair·sealed stage incarnation/검증 receipt와 exact 성공 유일성.
2. 불변 AnalysisResult descriptor·완전 section/selection index의 공개 결속·Go publication stamp/증거 있는 lineage.
3. Run COMPLETED·result/evidence hash·completedAt, dispatch의 확정 disposition/terminal receipt.
4. 원 publishAsLatest 의도에 따른 Record Book pointer 참여와 PERSISTED ACK Outbox.

일반 RunStore.Update로 COMPLETED만 저장하거나 Result Insert 뒤 다른 Tx에서 pointer/ACK를 넣지 않는다.
Record adapter가 자기 pointer SQL을 소유하고 Analysis는 공개 contract만 호출한다.
pointer의 정확 source/현재 pair 조건은 채택한 Context 정책으로 판정한다. 고정 Revision의 결과를 다른 현재 Revision의 최신 결과로 재라벨하지 않는다.
다른 Revision이 최신일 때의 publishAsLatest 동작/legacy pointer 인계는 AP01·LP gate이며 저장 설계가 자동 선택하지 않는다.

Published/Existing/DiscardedStale 등 receipt는 실제 consumer가 구분할 업무 결과 후보이며 callback 내부에서는 provisional이다.
Existing은 동일 Run/attempt/input/source/version/config·transport descriptor·stage/result/evidence binding 전체가 원 성공과 같을 때만 허용한다.
같은 hash라도 다른 Run/source를 덮지 않는다. source/content·claim·seal mismatch는 현재 문맥의 충돌/저장 이상으로 구분하고 부분 저장을 rollback한다.
원 commit UNKNOWN은 publication intent/fence/receipt로 복구한다. 새 result handle·재발행·ACK 생성 중복으로 해결하지 않는다.

## Workflow의 R2/A2

R2와 A2는 private source/result 권위에 묶는다. 일반 published Reader/status/list/latest가 private Run/결과/selection index를 노출하지 않는다.
Workflow-owned source/target/attempt/stage receipt로 준비하며 일반 admission의 published-only 검사를 완화하지 않는다.
최종 Workflow Tx에 Record R2·Analysis A2·lineage/latest pair·ReprocessingRun 완료·각 모듈 disposition/ACK가 함께 참여한다.
Record 성공 뒤 Analysis 실패·최종 commit 실패는 모두 rollback해 R1/A1을 유지한다. A2가 준비됐다고 Run을 먼저 공개 COMPLETED로 만들지 않는다.
최종 commit UNKNOWN도 원 pair/intent/receipt로 복구한다. callback의 Prepared receipt나 수신 custody는 commit 증명이 아니다.

prepare 단계에서 PERSISTED ACK를 보내지 않는다. 현재 Compute terminal/ACK receipt TTL과 최종 결정 창의 조정은
Context ADR-073 DRAFT gate다. 새 custody ACK·TTL 연장·무기한 private staging을 저장 모델에 몰래 도입하지 않는다.

## ACK Outbox와 control

Analysis가 자기 ACK Outbox를 소유한다. transport만 Normalization과 공유하며 같은 disposition 결정 Tx 안에서 row를 생성한다.
ackId·job/Run·attempt/generation·payload ID/transport SHA·resultHash·PERSISTED 또는 DISCARDED_STALE·stale 근거는 고정한다.
lease/retry/전송 시각만 바꿀 수 있고 재전송 때 원 ACK payload를 재생성해 다른 값으로 보내지 않는다.
전송 성공 직후 종료돼도 동일 identity로 재전송한다. result 재발행이나 COMPLETED Run 재실행으로 ACK 실패를 해결하지 않는다.

Analytics stale ACK는 정본이 허용한 old attempt/증가한 삭제 generation proof에 한정한다.
local FAILED·사용자 취소 의도·policy timeout만으로 새로운 stale 사유를 만들지 않는다. Compute FAILED/CANCELLED에는 완료 payload/ACK가 없다.
404/410을 일괄 성공 처리하지 않고 원 pinned expiresAt과 응답 계약으로 ACK_RESOURCE_EXPIRED 종료·만료 전 404/409 incident를 구분한다.
PERSISTED 결정은 원 commit 사실 아래 delivery한다. 후속 Book 삭제가 있었다고 이미 고정한 ACK를 stale로 변경하지 않는다.
정상 ACTIVE Guard를 ACK delivery/control에 일괄 적용해 삭제 뒤 Outbox를 영구 정지시키지도 않는다.

## 삭제·purge·인계

삭제 Scope Guard/Generation/Tombstone·DeletionRequest/count/checklist의 최종 권위는 Record다. Workflow의 짧은 Tx에서
같은 parent lock 아래 Analysis 실행/발행 차단과 정확 대상 closure를 고정한다. Analysis cleanup 진행률은 접근 허용 근거가 아니다.
Book 삭제 commit 뒤 새 admission/일반 read/publication은 차단하고, 기존 제어 권한의 cancel/ACK/cleanup/checkpoint는 재개 가능해야 한다.
Raw-only는 기존 Ledger/Analysis를 보존하며 sourceDeletionGeneration을 현재 raw generation과 일괄 비교하지 않는다.

자기 Run/result/stage/selection read model·input adoption/shared Artifact·grant/key·Compute 작업/산출물의 실제 부재를 component별로 확인한다.
cancel 접수·lease/TTL 만료·DB descriptor 삭제만으로 전체 purge COMPLETED를 선언하지 않는다.
ACK receipt·공유 Artifact의 다른 owner/Run 참조·active workspace와 정본 보관/control 책임을 확인한 뒤 정리한다.
root purge 뒤 필요한 최소 owner/control carrier/request receipt는 승인 보관 정책에 따라 남기고 private payload는 보존하지 않는다.

기존 PostgreSQL 중 TR 소유 범위만 인계한다. Snowflake 신규 ID와 legacy UUID/Compute ID·opaque item/reference를 별도로 보존한다.
Core `?::uuid`·local Artifact reference UUID parser를 새 Go ID에 그대로 사용하지 않는다. metadata 시간·원 canonical bytes/hash·
nullable/0/false/[]·lineage·원 receipt/lease/ACK/create/grant UNKNOWN intent는 항목별 실제 catalog/증거로 검증한다.
Core TR writer/Worker 중단 전제는 유지하며 같은 업무 데이터의 상시 dual-write 요구를 추가하지 않는다.
Member/Strategy/Backtest/Compute table은 인계 대상이 아니다. 자동 baseline/repair/replay·운영 DB reset은 수행하지 않는다.
