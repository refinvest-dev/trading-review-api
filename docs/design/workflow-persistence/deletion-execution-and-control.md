# WFP-P06~09 — 삭제 실행·증거·control

상태: [상세 계약](README.md)의 후보. [삭제 실행](../workflow-deletion-storage/execution-and-checkpoints.md)·
[control/remediation](../workflow-deletion-storage/control-and-remediation.md)을 메서드/receipt 수준으로 좁힌다.

## P06 claim/renew/release

| 호출 | 입력/반환 | 원자 조건 |
|---|---|---|
| ClaimNext | 소유 모듈의 검증된 단계/due/bounded query → typed claim/found | queue-only 짧은 Tx. 새 nonce/epoch·finite lease와 원 intent/phase ref |
| RenewClaim | 원 epoch/nonce·기대 operation/phase → current version/lease receipt | 만료/새 epoch 부활 금지·post-lock 시각·원 업무 deadline 유지 |
| ReleaseClaim | 현재 claim/effect checkpoint → 해제 receipt | 자기 lease만. UNKNOWN/send fence·원 intent/phase·누적 budget 삭제 금지 |

삭제와 재처리 claim은 각 소유 모델의 typed 입력/receipt다. 공통 SQL helper를 쓸 수 있어도 하나의 generic table/phase enum으로 업무를 합치지 않는다.
claim 뒤 Tx를 commit하고 parent-first plan Tx로 진입한다. renew/release가 parent 권위를 소비하면 동일 graph를 따르고
queue-only라면 암묵 FK/trigger도 parent 역대기를 만들지 않는지 검증한다. SKIP LOCKED는 queue용이며 정확 inventory/count에 사용하지 않는다.
renewal이 row version을 바꾸면 finish가 current row를 reload하고 원 epoch/nonce·intent를 대조한다. 원 외부 작업 시작 때 version을 무조건 재사용하지 않는다.

## P07 계획과 늦은 effect identity

PrepareDeletionWork는 원 request/closure·current control/claim·해당 단계의 검증된 coverage를 받아 bounded items를 만든다.
item은 원 owner/scope-generation·resource/incarnation·I/O intent/plan ref·effect fingerprint에 결속한다.
실제 외부 I/O 전에 intent와 필요한 deletion reservation을 commit한다. 계획/empty page만으로 component가 absent가 되지 않는다.
세부 capture page의 items와 진행 receipt는 같은 Tx로 저장하며 exact batch replay만 Existing이다. 다른 내용의 같은 batch를 merge하지 않는다.

RecordLateEffectIdentity는 **정상 data 경로가 아닌 control 보완**이다. 초기 dispatch/Run/attempt와 일치하는 job ID 등 원 효과를
현재 정리 권한/보존 계획 아래 연결한다. 원 논리 count·parent/child 세대·terminal 이력을 바꾸거나 새 dispatch를 생성하지 않는다.
old Worker의 만료한 claim으로 상태를 저장할 수 없다. 유용한 관측은 현재 control 담당자가 원 intent/remote proof를 검증해 받아야 한다.
이 보완은 신뢰할 수 없는 ID를 쓰는 공개 endpoint나 일반 Guard 우회가 아니다. Root가 없어도 원 관계·intent/effect·current claim을 입증해야 한다.
fresh control 권한으로 수용할 수 없는 관측을 버리고 전체 absence를 확정하지 않는다. unresolved coverage/복구 자료로 남길 수단은 실제 runtime gate다.
Normalization Run fence는 job ID 미확인도 처리하지만 Analytics에는 동등한 계약이 없다. 이 메서드만으로 Analytics actual absence가 해결되지는 않는다.

## P08 checkpoint/완료/실패

| 메서드 | 입력/반환·원자 변경 |
|---|---|
| RecordAbsenceAndAdvance | 원 plan/item·검증 proof·current request/epoch/version → item evidence·모듈 component 진행·부모 전이 receipt |
| CompleteDeletion | 고정 checklist·전 모듈 exact coverage·원 dependency/late effect 해소 → COMPLETED/원 completion receipt |
| FailDeletion | 승인 safe failure·현재 budget/원 deadline·잔여 coverage → FAILED·차단 유지·정리 참조/경보 의미 |

Proof는 component·resource incarnation·원 요청/세대·actual absence 범위/시각을 결속한다. struct/boolean 보유가 검증 증거를 대신하지 않는다.
각 모듈이 자기 DB rows/index/stage를 purge하고 체크포인트한다. 교차 pointer/closure 변경은 같은 Workflow Tx에서 조율한다.
batch 저장/Root CAS·참여 모듈 중 하나라도 실패하면 callback까지 error를 전파하고 해당 Tx 전체 rollback한다.
이전에 commit된 batch 증거는 유지한다. 부분 I/O 성공과 저장 오류를 같은 bool로 축소해 누락/부분 commit하지 않는다.
완료는 원 required checklist·capture coverage·원격/공유 자원·child 의존성·미해결 write/create를 함께 판정한다.
취소 접수/lease·TTL 만료/404/ACK 성공·root DELETE 건수는 actual absence가 아니다. 미확인 Analytics component를 0/NOT_APPLICABLE로 생략하지 않는다.
정상 Pending/작업 없음은 dependency 실패가 아니다. claim/poll·네트워크 재전송·업무 실패·새 remediation attempt의 counter를 분리한다.
새 request/worker 재시작·lease 갱신으로 원 SLA나 누적 예산을 초기화하지 않는다. Go 수치/예산은 정책 gate이며 Core 값을 그대로 채택하지 않는다.

## P09 remediation

RemediateDeletion은 운영 actor/복구 근거·원 FAILED·exact owner/scope-generation·불변 parent/잔여 coverage와 새 ID를 받는다.
원본/기존 successor를 공통 parent/안정 request 순서로 확인하고 새 request·remediationOf·원 count/checklist origin·검증 item 연결을 원자 저장한다.
원 FAILED/count/provenance·원 SLA 이력은 바꾸지 않는다. 새 attempt는 자기 lease/version을 가지며 이전 lease를 복사하지 않는다.
같은 remediation 의미의 Existing은 exact 관계/범위를 비교한다. 다른 request의 COMPLETED나 checkpoint 개수만 복사해 새 완료를 만들지 않는다.
직접 successor와 chain·owner/scope-generation 원본 identity를 별개로 검토한다. 모든 request에 동일 unique를 적용해 새 remediation을 막지 않는다.
새 requestedAt을 원 count snapshot 기준 시각으로 재표기하거나 기존 backup 보관 상한을 연장하지 않는다.
Root 이후 carrier/빈 Session Book·parent/child overlap의 proof 공유·운영 profile·legacy 관계는 기존 WF-G06/07/08 조건이다.
