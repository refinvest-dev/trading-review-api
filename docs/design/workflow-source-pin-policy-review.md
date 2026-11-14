# Workflow 정상 legacy source pin 부족 논의 연결

> **2026-11-15 채택 후속:** [현재 채택 정책](workflow-policy-decisions.md)·[기록](../../engineering/WORKFLOW_POLICY_ADOPTION_REVIEW.md)이 우선한다.
> 아래는 채택 전 검토/당시 source·미확정 상세다. 과거 미채택 표기로 이번 명시 채택을 취소하지 않는다.
> exact 계약·수명/삭제·profile/legacy는 관련 구현 전 문서 설계로 확정하며 새 업무 구현/활성화는 별도다.

## 채택 전 검토와 남은 상세


상태: **④ 미채택 후보 연결**, Context [PR](https://github.com/refinvest-dev/context/pull/71) `9f63fa8da5171704dc0efb74c18af8a1e6f5199e` 기준.
[제품 후보](https://github.com/refinvest-dev/context/blob/9f63fa8da5171704dc0efb74c18af8a1e6f5199e/docs/TRADING_REVIEW_REPROCESSING_SOURCE_PIN_POLICY_DRAFT.md)·[③ receipt](workflow-receipt-policy-review.md)·
[admission 저장](workflow-reprocessing-storage/admission-and-identities.md)·[WFP](workflow-persistence/queries-and-admission.md)·
[검토 기록](../../engineering/WORKFLOW_SOURCE_PIN_POLICY_REVIEW.md)을 함께 읽는다. ①~④는 미채택이며 새 업무 코드는 추가하지 않는다.

## 원인 분류와 모델 경계

| 사실 | Go 처리 경계 |
|---|---|
| malformed·foreign·현재 접근 거절 | 기존 inbound/authority·비노출. source pin 부족 진단으로 존재를 알리지 않음 |
| DB/registry/remote 일시 장애 | 기술 error/유한 복구. nil/부재로 삼켜 정상 legacy 부족 decision을 만들지 않음 |
| 저장 decoding·hash/lineage 무결성 이상 | 저장/운영 오류. 신규 입력400이나 정상 No-Run 거절로 숨기지 않음 |
| 정상 legacy profile의 필요 pin 표현 한계 | 지원 source/type/profile facts. 기존 source를 잘못된 Domain이라고 단정하거나 fake 값으로 Restore하지 않음 |
| authoritative evidence로 lossless 확인 가능 | 원 profile·exact evidence/현재 Guard 아래 확인. 최신 default/자동 repair와 구분 |
| full pin 확정·확정 business failure | WP02의 recorded FAILED Run/receipt 후보. 모든422를 No-Run으로 바꾸지 않음 |
| 원 request/receipt·commit 불명 | ③의 원 fence/effect 복구. 새 source 부족 rejection으로 기존 key를 덮지 않음 |

정상 optional absence·미확인 pin·필수 field 손상은 다르다. type/profile이 실제 요구하는 사실을 검증한다.
ErrNotFound 하나를 모든 경우의 정상 부족으로 해석하지 않는다. Go error wrapping/원인 분류를 보존하고 문자열 비교로 분기를 만들지 않는다.
source가 과거 profile에서 유효했다면 그 projection으로 lossless하게 읽는다. 새 Aggregate 불변식을 통과시키기 위해0/빈 hash·가짜 lineage/Session을 만들지 않는다.
Domain New 입력 검증과 Restore 저장 검증·legacy capability 판정을 혼합하지 않는다. platform이 지원 source/사업상 거절 정책을 소유하지 않는다.

## No-Run은 versioned 후보이며 기존 Result의 NULL fallback이 아님

Context 우선안은 검증 가능한 source/type/profile만 실행하고 정상 pin 부족은 versioned 영속 거절로 다루는 것이다.
현재422는 recorded FAILED Run 참조 필수다. 기존 Result의 RunID를 nil/0으로 만들거나 일반 ErrorResponse로 반환하는 변경은 하지 않는다.
새 variant/code·request comparison evidence·receipt ID 여부/수명/consumer는 미정이다. 현재 DTO/schema·handler를 구현하지 않는다.

채택 후라면 '확정 Run admission/rejection', 'Run 없는 지원 source 거절', '기술 error/UNKNOWN'을 손실 없이 구분해야 한다.
정확 Go type·discriminant·method는 실제 소비자가 생길 때 정하고 BaseReceipt/interface{}·공통 부모를 선제 도입하지 않는다.
포인터 nil·zero value 하나에 거절·미접수·미확정을 겹쳐 표현하지 않는다. Run 없는 decision에 유효한 Aggregate ID/attempt를 발급하지 않는다.
receipt 자체 ID가 필요한지 아직 정하지 않았으므로 신규 Snowflake Aggregate/table을 생성하지 않는다.

불명 pin을 표현하는 request evidence와 실행 가능한 logical key/execution binding은 다른 타입/역할이다.
source/target/hash 일부를 확인했다고 실행 함수에 전달할 완전한 facts가 되지 않는다. 실패시 빈 hash/현재 config를 반환하는 helper를 만들지 않는다.
request DTO·C/Q/Result·Domain/Reader View·row는 구분하며 HTTP status/code/schema는 소유 계약/mapper 경계를 따른다.

## 소유권·Tx·Reader/Store

Record가 원 public request·source 지원 판단과 ReprocessingRun 관련 decision을 소유한다.
Analysis의 exact source facts는 같은 Tx의 공개 능력으로 확인하고 Workflow는 이를 매핑/조율한다.
Record가 Analysis 내부 model/Repository를 import하거나 Workflow가 별도 unsupported-source Aggregate/진행 테이블을 소유하지 않는다.
실제 소비자별 작은 Tx-bound 능력/함수 주입·module.go 조립을 유지한다. 모든 Use Case에 interface를 강제하지 않는다.

No-Run을 채택한다면 원 namespace fence·현재 Member/owner/Guard·원 request 의미·source 판정 evidence와 decision/mapping은 같은 짧은 실제 PostgreSQL Tx에서 결속한다.
source/profile의 판정 snapshot과 기존 전체 writer lock/CAS 규칙이 참여해야 한다. Tx 밖에서 읽은 evidence는 bound 단계에서 incarnation/유효성을 재확인한다.
pin/복구 상태가 바뀐 사이 이전 거절을 무조건 commit하지 않는다. 정확 근거/제약·전체 writer graph는 물리 설계/실제 수용 gate다.
일반 Insert/Update/upsert·별도 receipt 예약 Tx로 원자 admission을 우회하지 않는다. fake logical fence/미확인 hash를 도입하지 않는다.

command의 원 request claim/decision 기록은 Store/소비자 능력이며 순수 상태/지원 projection은 Reader다.
GET에서 자동 repair·receipt 기록·Compute poll을 하지 않는다. 외부 Compute/Storage 확인은 Tx 밖의 별도 준비/검증으로 나눈다.
해당 I/O 실패를 정상 legacy 부족으로 바꾸거나 Tx 안에서 remote 증명을 기다리지 않는다.

## 원 key·복구·실행 재접수

known key는 원 receipt/commit을 먼저 복구한다. 원202/기록실패를 현재 source pin 부족으로 No-Run에 다시 결속하지 않는다.
같은 key·동일 요청은 현재 접근 승인 뒤 원 decision을 replay하며 pin evidence가 나중에 생겨도 자동 실행하지 않는다.
같은 key·다른 request/profile 의미는 기존 conflict/호환성 검토 대상이다. profile/Book을 namespace에 추가해 회피하지 않는다.
별도 승인 복구 뒤 새 실행은 **새 key의 정상 admission**이다. Run 없는 거절 receipt를 FAILED parent/retryOf로 사용하지 않는다.
이때 실제 pin/logical key를 확정하고 기존 active/success·exact execution 관계를 확인한다. fake hash 공간의 uniqueness로 대체하지 않는다.
명시 retry parent가 있는 요청은 ②의 현재 접근·exact parent/chain·이전 effect 검증을 먼저 적용한다. No-Run 분류로 그 자격 검사를 우회하지 않는다.

거절 outcome도 commit 확인 후 반환한다. 저장 error는 rollback, UNKNOWN은 [ADR-0001](../adr/0001-transaction-bound-capabilities.md)과 원 key/fence 복구를 따른다.
callback 임시 결과·SELECT miss·HTTP context 취소만으로 미접수/거절 확정을 추정하지 않는다.
복구는 별도 유한 budget/claim·현재 권위가 필요하며 Background 무기한 goroutine/전체 Use Case 무조건 retry로 만들지 않는다.

## immutable source·삭제·수용

원 descriptor/manifest/evidence/receipt의 exact profile이 필요한 pin을 증명하는지 검증한다. 현재 default/새 Analysis·하위 hash로 채우지 않는다.
원 source 제자리 수정·가상 Session·삭제된 raw/backup 복원·TTL 연장으로 지원 상태를 만들지 않는다.
명시 이관/복구가 필요하면 별도 정책/검증으로 처리하고 source ID/hash/createdAt·provenance를 보존한다. 새 upload는 새 source/lineage다.
현재 authority/Guard는 거절 replay에도 우선한다. raw-only의 retained Ledger/Analysis와 Book 삭제를 혼동하지 않는다.
Run 없는 receipt의 수명/삭제/backup·최소 marker를 'Run이 남는 동안' 규칙으로 해결할 수 없다. 새 TTL/보관 예외는 채택하지 않는다.

기존 WUC-05/WFP-P03/P11/P12·WR-G01/02/07/08·WR-DRAFT-01~14에 원인 분류·원 decision 불변·새 key·snapshot/UNKNOWN·
삭제/수명·lossless evidence 사례를 연결한다. 새 semantic ID·실행 결과·hash/vector·schema/SQL/runtime은 추가하지 않았다.
후속은 ①~④ 채택/보류/수정 결정표와 versioned variant/consumer·수명/삭제·운영 수용/전파 계획이다. 업무 구현 전환은 별도다.
