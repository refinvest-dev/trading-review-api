# bounded cleanup·checkpoint·UNKNOWN

[삭제 실행](../workflow-deletion-storage/execution-and-checkpoints.md)·[예약 전환](transactions-and-retirement.md)을 보완한다.
queue claim/lease는 실행 소유권이며 원 효과 receipt나 삭제 부재의 증거가 아니다. 새 Workflow engine/독립 진행 table을 만들지 않는다.

## 추가 진단30일 정리

원 최초 영속 decision 시각과 policy profile을 기준으로 UTC P30D를 판정한다. replay/조회/Worker retry/renew로 시각을 이동하지 않는다.
DB가 잠금을 얻은 뒤의 authoritative now를 사용하며, caller clock/오래된 transaction timestamp로 장시간 대기 뒤 적격성을 확정하지 않는다.
최소 descriptor·필수 witness/감사는 정리 대상에서 제외한다. 진단으로 잘못 분류된 필수 근거가 있으면 분류/저장 설계를 고치며 자료를 지우고 새 admission을 허용하지 않는다.
명시 삭제는30일보다 먼저 적용될 수 있다. 삭제 control이 활성화되면 정상 진단 정리가 scope 삭제 경로와 경쟁해 자료를 재생성하지 못하게 한다.
DB 진단 제거는 원 namespace incarnation·현재 scope/control·진단 identity/version·현재 claim에 조건부로 수행하고 checkpoint와 같은 Tx에 저장한다.
외부 진단 copy는 정확 object incarnation의 intent → Tx 밖 삭제/부재 확인 → fresh finish Tx다. object TTL/취소 접수/ACK를 실제 부재로 대신하지 않는다.

## bounded 실행과 재시작

| 단계 | 영속 자료와 검증 |
|---|---|
| claim | 유한 batch의 작업 identity·epoch/nonce·lease. 부모/namespace 잠금을 섞지 않고 commit |
| plan | 원 closure/receipt ref와 제한된 candidate key/resource 목록·cursor. 계획 자체는 현재 권위가 아님 |
| execute | fresh key-first Tx의 incarnation/control/claim/version 검증·조건부 DB 변경·작업 receipt/checkpoint |
| 외부 I/O | 이미 commit한 exact intent 사용. 새로운 locator/token/effect를 임의로 생성하지 않음 |
| finish | fresh key-first Tx에서 현재 원 identity/claim을 다시 확인하고 실제 부재 증거/진행을 원자 기록 |

key/diagnostic/object 목록을 Root Aggregate 전체로 Load하거나 한 번에 heap에 모으지 않는다. 고정 작업 집합·안정 cursor·bounded page로 진행한다.
keyset/page의 정확 SQL·index·late discovery와 closure 관계는 물리 gate다. 스캔 끝만으로 late write 부재를 증명하지 않는다.
현재 platform Scope의 Exec/Scan 기술 기반이 bounded rows/Close/취소를 보장하는 새 업무 API라는 뜻은 아니다.
필요한 bounded executor 능력을 설계/검증하며 pool 우회·callback 밖 Tx 사용으로 부족을 해결하지 않는다.

claim 갱신은 현재 epoch/nonce와 최신 row version을 사용한다. renew 이후 예전 version을 들고 완료하지 않는다.
claim을 재선점해도 원 item/resource/operation identity·최초 decision·control anchor는 바뀌지 않는다.
stale worker는 lease/phase뿐 아니라 slot incarnation도 비교한다. 같은 key가 합법적으로 해제/재접수된 뒤에는 version 값이 우연히 같아도 과거 효과를 적용할 수 없다.
counter overflow·필수 version/nonce 누락·legacy decode 결함은 명시 오류다. 초기값/새 UUID로 read repair하지 않는다.

## 실패·UNKNOWN 분류

| 사건 | 결과 |
|---|---|
| callback 오류/취소/panic | Runner rollback/자원 정리, 원인/panic 보존. checkpoint 부분 commit 금지 |
| CAS0 | lost claim·version/phase/control 변경·다른 incarnation·missing/integrity를 현재 자료로 구분. 무조건 성공/재시도 아님 |
| commit 성공 뒤 응답 유실 | 원 durable operation/item receipt와 권위 DB/fence로 재확인. 새 effect/key 생성 금지 |
| commit UNKNOWN + SELECT miss | rollback 증거가 아님. ADR-0001 유한 recovery/원 identity를 유지 |
| control FAILED/미완료 | 기존 차단 유지. retry가180일 clock 시작/갱신 또는 live key 해제가 아님 |
| 원 payload 제거 뒤 외부 I/O 실패 | durable intent/미완료 checkpoint로 재개. 예약을 풀거나 실제 부재를 선언하지 않음 |

원 효과 receipt의 저장 위치/최소 수명도 운영 복구에 충분해야 한다. payload 정리와 함께 유일한 commit 증거를 먼저 버리는 설계를 피한다.
다만 정상 request 원장/Run payload를 최소 차단 정보에 복제하지 않는다. 원 checkpoint/control의 허용된 최소 증거와 원 금융 자료를 구분한다.
terminal FAILED 삭제를 일반 nonterminal retry로 되돌리지 않는다. 기존 remediation request/coverage 관계를 따르고 원 count/decision/증거를 보존한다.
일반 조회/브라우저 취소는 cleanup/cancel/retry를 시작하지 않는다. 요청 timeout·장기 작업 deadline·lease·정책 만료는 독립 clock이다.

## 완료와 관측

DB 제거 checkpoint와 object/Compute/권한/키 component 실제 부재를 각각 기록한다. 필요한 전체 증거가 갖춰졌을 때만 기존 DeletionRequest 완료 경계를 진행한다.
retired 최소 차단의 정책상 보존은 허용된 control 자료이며 원 payload purge 완료와 구분한다. 차단180일 경과 자체는 삭제 완료 증거가 아니다.
Normalization 전용 actual-absence proof를 Analytics로 전용하지 않는다. Analytics remote fence/late create·실제 부재 계약 gap은 여전히 gate다.
관측에는 bounded item ref·안전한 오류 분류/시도·지연만 남긴다. 원 key/descriptor·credential/locator·SQL 원문을 로그로 복제하지 않는다.
운영 batch/주기 설정은 가능하지만 P30D/P180D·원 pinned policy를 임의 .env로 변경하지 않는다.

## 필수 근거·보호 자료 정리

[witness/진단 분류](witness-and-diagnostics.md)의 필수 descriptor/근거는 진단30일 정리와 분리한다. 동수명 참조의 대상까지 보존돼야 한다.
[보호 key/control](key-and-control-protection.md)의 capsule은 유효 예약의 최소 key 참조에 한정하며 원장/진단과 암호 키/삭제 수명을 혼합하지 않는다.
crypto key를 지운 사실만으로 DB/object/backup의 실제 부재를 선언하지 않는다. 역할별 자료·버전·원 intent/checkpoint를 검증한다.
lookup secret 정비 회전은 cleanup/retire/release를 포함한 모든 mutation writer를 차단/정리해야 한다. 기존 clock/삭제 SLA는 멈추지 않는다.
