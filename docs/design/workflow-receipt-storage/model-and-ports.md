# 저장 모델·작은 소비 능력

입력은 [ADR-081 정본](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md)·[admission 계약](../workflow-admission-contract.md)이다.
아래 필드/이름은 기술 후보이며 새 공개 DTO·migration 또는 구현된 struct가 아니다.

## 역할별 최소 자료

| 역할 | 필요한 자료 | 금지/수명 경계 |
|---|---|---|
| namespace 예약 header | owner/operation의 key 참조·slot incarnation·저장 version·원 scope/control 결속·예약 표현 종류 | Book/profile을 unique namespace에 추가하지 않음. payload 제거 전에도 예약 유지 |
| live 최소 원장 | 원 contract/profile·lossless request intent·reason/명시 parent audit·판정에 필요한 verified facts·원 decision 종류/code·해당할 때 정확 Run 참조·최초 decision 시각 | 현재 Run 상태/HTTP bytes로 원 admission 추정 금지. 관련 삭제가 Book 수명보다 우선 |
| 추가 진단 | 필수 비교/판정/감사에 속하지 않는 allowlist 자료·최초 decision 기반 만료 | 전체 body/CSV·credential/locator/token·거래 결과 저장을 기본값으로 삼지 않음 |
| retired 최소 차단 | 보호된 key 참조·삭제 scope/generation/control·anchor revision/policy/expiry 결속 | descriptor/Config/Run 결과를180일 보존하지 않음. 정상 Reader/replay에 반환하지 않음 |

세 수명은 세 table/공통 Aggregate를 의미하지 않는다. 기술 우선안은 유일한 예약 header를 유지하고 live payload를 분리하는 것이다.
삭제 직후 header가 아직 live 표현이어도 현재 원 scope의 control/Guard가 차단을 판정한다. retired로 변환될 때까지 key가 자유로운 것으로 해석하지 않는다.
header/control은 삭제된 Book/Member row 생존에 의존하지 않는다. business FK/cascade로 예약까지 지워지거나 root 내용 복구가 필요해지는 모델을 피한다.
정확 table 분리·FK/암호화·index는 [검토 gate](review-and-acceptance.md)이며 header 이름 자체가 새 Aggregate 선언은 아니다.

## descriptor·witness

request intent에는 원 source 식별·outputs/target/config/publish 의도·reason/retry parent·profile별 필수 의미를 손실 없이 보존한다.
verified facts는 실제 확인된 pin/버전/근거와 구별한다. hash 하나만 저장하고 다른 descriptor를 같다고 판정하지 않는다. logical root/hash projection은 ADR-080을 변경하지 않는다.
정상202·Run이 있는 기록410/422·versioned No-Run 거절은 서로 다른 원 decision이다. 현재FAILED로 최초202를 바꾸지 않는다.
No-Run에는 Run/attempt·완전 pin/logical key를 만들지 않는다. 확인한 정상 부족 근거 중 원 판정에 필수인 witness는 원장 또는 같은 수명의 durable 참조로 보존한다.
필수 witness가30일 진단만 가리키는 dangling ref가 되지 않아야 한다. 원장 필수 자료 손상은 기술/정합성 오류이며 신규 admission/No-Run 거절로 덮지 않는다.
cross-key 수렴도 request별 descriptor/reason/시각/원 decision은 유지한다. 원 Run.reason·기존 mapping은 수정하지 않는다.
정확 필드 allowlist·profile별 최대 크기·직렬화/legacy decoding 표는 구현 전 산출물이며 원 raw 자료 전체 보관으로 대체하지 않는다.
현재 principal/Member authority·target Guard 판정 전에는 과거 payload를 외부 projection에 쓰지 않는다. namespace header의 최소 control lookup과 민감 원장 decoding/정상 replay 권한은 구분한다.

## 독립 식별자와 버전

| 값 | 의미 |
|---|---|
| slot incarnation | 한 namespace 예약이 생성되어 해제될 때까지의 불변 식별. 같은 key 재접수는 새 값 |
| row version | 해당 incarnation 내 조건부 변경 순서. 갱신/renew마다 최신 값을 확인 |
| claim epoch/nonce/lease | 현재 실행 소유권. slot identity나 row version과 대체 관계가 아님 |
| control anchor revision | 완료/실제 복구에 따른 유효 clock 판정 버전. 재시도 횟수가 아님 |
| operation/item receipt | 원 durable 효과/작업 identity·결과. claim 교체가 새 효과를 의미하지 않음 |

row version만으로 삭제 후 같은 key가 새 row/version으로 돌아오는 ABA를 막을 수 없다. timestamp 또는 매번 초기값0을 incarnation 대용으로 사용하지 않는다.
신규 기술 식별자의 구체 알고리즘은 물리 설계에서 검증한다. 업무 Aggregate의 Snowflake·legacy ID/hash/token 보존 규칙을 바꾸지 않는다.
legacy에 필수 식별/decision 근거가 없으면 검증된 mapping/이관 또는 중단 사유를 기록한다. read 시 임의 생성·NULL→0·원 pin 재계산은 하지 않는다.

## Reader와 command Store

| 소비 능력 후보 | 입력/반환·원자성 |
|---|---|
| ReceiptReader | 현재 승인 scope의 committed decision/View만 조회. mutation/repair/poll/새 receipt 생성 없음 |
| Admission 참여 | 원 namespace/key·정확 request 의미 → 현재 Guard 뒤 기존 decision/차단 또는 새 admission의 원자 receipt |
| LockExistingReservation | worker의 기존 key ref+예상 incarnation → 같은 Tx의 현재 예약. 없다고 새 빈 예약 생성 금지 |
| RetireReceipt | 잠근 예약·현재 삭제 control/claim·expected version·정확 작업 identity → payload 제거/예약 전환/DB checkpoint의 원자 receipt |
| RemoveDiagnostics | 현재 원장/진단 identity·원 decision clock·claim → 필수 원장 보존, 추가 진단 정리 checkpoint |
| ReleaseRetiredKey | 현재 retired incarnation·control anchor/policy·현재 시각 판정 → 정당한 예약 해제/작업 receipt |

이는 interface를 미리 생성할 목록이 아니다. 소비자별 작은 interface/함수 주입을 허용하며 동일 공개 계약은 직접 연결한다.
command용 Load는 Store이고 Reader와 구분한다. 일반 Update/Save/upsert가 Admission/Retire/Release의 원자 범위를 우회하지 못하게 한다.
업무 계약에 pgx.Tx·platform Scope·root Module handle을 노출하지 않는다. composition에서 같은 Scope로 bound 능력을 주입하고 다른 pool/종료 scope/중첩 commit은 거절한다.
typed 결과는 기존 receipt replay·stale claim/version·missing/integrity·UNKNOWN을 구분한다. SQL/driver 원문·과거 scope는 public 오류에 노출하지 않고 errors.Is/As와 원인 wrapping을 유지한다.

## key 보호와 회전

key 원문은 로그/진단의 기본 자료가 아니다. 보호된 lookup 표현도 owner/operation의 같은 key를 확실히 찾고 유일하게 예약할 수 있어야 한다.
HMAC key version을 public namespace에 추가하거나 회전 전후 중복 slot을 허용하지 않는다. 회전 중 구/신 표현의 동일 key 충돌 처리·원자 migration·복원 시 key 가용성을 검증한다.
HMAC/hash만으로 익명화·삭제 예외를 주장하지 않는다. retired 자료 접근은 일반 Reader와 분리하고 감사/최소 권한·backup 정책을 따른다.
정확 표현/회전 SQL·키 custody와 회복 가능성은 보안/물리 gate다. 임의 알고리즘 채택이나 .env secret 추가는 이번 작업 범위가 아니다.

## 필드·보호 표현의 후속 명세

역할별 최소 자료는 [descriptor/decision](descriptor-and-decision.md)·[witness/진단](witness-and-diagnostics.md)에서 원 필드 경로로 상세화했다.
[key/control](key-and-control-protection.md)의 기술 권고는 keyed lookup tag·제한된 encrypted key capsule·root 독립 control이며 capsule에는 원 request/Config/result를 포함하지 않는다.
lookup secret 회전은 초기에는 모든 관련 writer를 차단한 검증된 정비 전환이다. 단순 dual-read나 epoch별 unique로 mixed writer 유일성을 주장하지 않는다.
[codec/legacy](legacy-and-codec.md)의 nested extension/값 동등성·정확 크기/이력 gate를 따른다. API DTO·Domain/저장 envelope를 그대로 공유하지 않는다.

## 물리 우선안 연결

[물리 모델](physical-model.md)은 profile·slot·lookup·ledger·diagnostic·scope binding 후보로 역할을 배치한다.
새 업무 Aggregate/공통 receipt queue는 만들지 않는다. slot UUID는 기술 incarnation 후보이며 업무 Snowflake·legacy ID를 바꾸지 않는다.
[SQL/잠금](sql-and-lock-plan.md)은 모든 receipt mutation에서 기술 profile SHARE→namespace advisory fence→기존 slot/lookup을 먼저 확보한다.
Run/control의 정확 FK·cross-row presence·전체 writer/권한은 실제 schema/경합 검증 전 미확정이며 generic Update가 원자 Store를 우회하지 않는다.
