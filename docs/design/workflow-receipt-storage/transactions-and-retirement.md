# 예약 공백 없는 삭제 전환·Tx

[WFP 공통 graph](../workflow-persistence/sql-locks-and-acceptance.md)·[삭제 Tx](../workflow-deletion-storage/transactions-and-locks.md)의 확장 기술 우선안이다.
명령의 namespace fence와 Guard 뒤 semantic 비교는 별개다. Worker의 기존 예약 전환/해제도 key를 건드리므로 namespace 선행 순서에 참여한다.

## 실제 Tx 경계

```text
queue-only claim Tx → COMMIT
bounded plan Tx: 필요한 key ref/원 scope/control/work identity 계획 → COMMIT
key-first 실행 Tx:
  기존 namespace 예약 잠금
  → 필요한 carrier/Account/Book/원 source·현재 target 집합을 공통 안정 순서로 잠금
  → current Guard 확인·필요한 논리 fence
  → 필요한 Run/Dispatch·DeletionRequest/control·work item을 공통 rank로 잠금
  → 현재 control·incarnation·claim/version/phase·post-lock clock 최종 검증
  → payload 전환/제거 + 예약 유지 + DB checkpoint/원 효과 receipt
  → COMMIT
외부 Object I/O는 durable intent 이후 Tx 밖, fresh finish Tx로 실제 결과 기록
```

plan은 key ref를 발견하는 단계다. parent/control을 이미 잠근 Tx에서 namespace key 잠금을 추가하지 않는다.
queue-only claim은 부모를 얻지 않고 짧게 끝낸다. plan과 실행 사이의 변경을 예상하므로 계획만으로 권한/현재 control을 증명하지 않는다.
실행은 key-first로 현재 값을 다시 읽는다. 계획/선행 read의 control snapshot은 최종 권위가 아니며, 관련 control/work 잠금을 rank에 맞게 얻은 뒤 검증한다.
required row가 앞 rank에 추가로 발견되면 rollback/종료 후 새 순서로 재계획한다.
기본은 key당 짧은 Tx다. bounded 여러 key batch를 택하면 key 자체에도 안정 순서를 정하고 실제 FK/trigger/unique 잠금을 검증해야 한다.
claim/item과 namespace가 같은 물리 row라면 별칭만 나누어 graph가 성립한다고 하지 않는다. 실제 row/queue 분리 여부는 물리 gate다.
모든 단계는 ADR-0001의 같은 실제 Tx에 bound된 능력으로 수행한다. capability를 callback 밖/비동기 goroutine에 보관하지 않는다.

## 삭제 요청 직후부터 전환까지

삭제 요청은 자기 request key와 scope Guard/control을 원자 저장한다. 그 짧은 Tx에서 모든 receipt key를 열거/잠그지 않는다.
기존 admission의 scope 결속과 모든 writer의 같은 Guard 참여가 삭제 시점 closure를 고정해야 한다. 새 정상 receipt가 삭제 commit 뒤 같은 scope에 추가되면 안 된다.
기존 slot은 전환 전에도 그대로 예약돼 있다. replay/새 admission은 요청 대상뿐 아니라 slot의 원 scope/current control을 확인해 삭제된 원장을 읽거나 key를 재결속하지 않는다.
이후 bounded Worker가 각 slot을 최소 차단으로 전환하고 민감 원장/진단을 기존 삭제 SLA에 맞게 purge한다.
삭제 commit·원장 DB 제거·외부 자료 실제 부재·control 완료는 서로 다른 사건이다. marker 생성만으로 전체 삭제 COMPLETED를 선언하지 않는다.

### 다른 Book으로 같은 key를 재사용하는 경합

1. 기존 key K는 Book A에 결속돼 있고 A 삭제 commit 이후 아직 live 표현이다.
2. 현재 접근이 허용된 Book B의 요청도 owner+operation+K를 먼저 예약/잠근다. Book은 namespace에 포함하지 않는다.
3. 현재 B의 접근 판정과 기존 A의 삭제 control을 검증한다. A가 retired 또는 삭제 차단 중이면 기존 conflict 의미이며 A 정보는 노출하지 않는다.
4. retirement Worker도 K → 원 carrier/Guard/control → work item 순서다. 두 경로가 같은 K를 직렬화하므로 전환 틈의 신규 admission을 허용하지 않는다.

현재 요청 대상이 foreign/삭제 상태면 기존 비노출/삭제 오류가 우선한다. namespace 잠금은 과거 scope 존재를 반환할 권한이 아니다.
기존 scope와 현재 target이 다르면 필요한 두 scope 집합을 모아 안정 순서로 처리한다. K → Guard B → 더 앞 순서의 Guard A를 나중에 추가하는 구현을 허용하지 않는다.
이미 Book A를 잠근 삭제 Worker가 K를 뒤늦게 잡는 순서는 위 admission과 교착할 수 있으므로 사용하지 않는다.
원 scope root가 purge됐으면 기존 control carrier로 판정한다. missing Book/Member를 FREE 또는 owner 검증 면제로 해석하지 않는다.

## Retire의 조건과 원자 변경

현재 incarnation·원 scope/control binding·진행 phase·현재 claim epoch/nonce·lease·loaded row version·control revision을 검증한다.
잠금 대기 뒤 authoritative UTC 시각으로 lease/eligibility를 다시 판정한다. 요청 시각/Tx 시작 시각만 사용하지 않는다.
동일 예약의 유일성을 유지하면서 live payload를 제거하고 최소 차단 결속으로 바꾼다. control anchor가 아직 없으면 expiry 미정의 차단 상태로 유지한다.
DB payload 제거·예약 전환·그 DB 항목 checkpoint·원 효과 receipt를 같은 실제 Tx로 묶는다. 하나라도 실패하면 부분 진행을 commit하지 않는다.
외부 진단 object가 있으면 정확 resource incarnation의 durable cleanup intent를 먼저 기록하며 외부 부재가 확인될 때까지 해당 증거는 미완료다.
차단 header는 원 descriptor/Config/Run 결과의 보관 장소가 아니다. 공개 Reader에서 marker로 원 receipt를 복원하지 않는다.

금지: 원 key row 삭제 commit → 나중에 marker insert. 새 slot을 먼저 별도 commit하는 public admission도 금지한다.
기존 slot이 없으면 신규 claim 생성으로 복구하지 않는다. 원 operation/item receipt·권위 DB·현재 control을 확인해 이미 처리됨/UNKNOWN/정합성 결손을 구분한다.
원장 누락/미완성 NULL을 정상 Replay/No-Run/ID0으로 바꾸지 않는다. missing 하나만으로 rollback/작업 완료를 단정하지 않는다.

Raw-only는 retained Ledger/Analysis/Book 원장을 일괄 전환하지 않는다. 실제 삭제 closure에 속한 raw/진단 copy를 정리하고 보존 대상과 정확히 구분한다.
No-Run 원장도 해당 삭제 closure 자료지만 Run count에 가산하지 않는다. 부모 scope/header/control·공유 자원 관계는 원 closure 증거와 연결한다.
전체 writer/FK/trigger/인덱스 및 실제 SQL 경합은 [수용 계획](review-and-acceptance.md)의 미실행 gate다.

## 물리 namespace fence 구체화

[SQL/잠금 우선안](sql-and-lock-plan.md)은 기술 profile SHARE→transaction namespace advisory fence→기존 slot/lookup→기존 carrier/Guard/control 순서로 이 문서의 key-first 단계를 구체화한다.
profile/namespace를 부모/control 잠금 뒤 추가하지 않는다. queue claim/계획은 별도 commit 후 새 실행 Tx다.
아직 없는 key도 advisory fence로 직렬화하고 신규 slot/lookup/원장/decision은 같은 Tx에서 완성한다. 미완성 슬롯 별도 commit은 금지한다.
전환/해제에 같은 prefix를 적용하며 현재 profile/slot incarnation/claim/control/clock 검증을 생략하지 않는다. actual SQL/경합은 미실행이다.
