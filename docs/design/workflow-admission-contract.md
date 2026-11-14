# Workflow request/receipt·No-Run 계약 연결

상태: **ADR-080 후속 구현 전 계약 설계**, 2026-11-15. Context [PR](https://github.com/refinvest-dev/context/pull/74) `7947e025abd41cb28f6e34d0632d3e6f7297b326`의
[admission 상세안](https://github.com/refinvest-dev/context/blob/7947e025abd41cb28f6e34d0632d3e6f7297b326/docs/TRADING_REVIEW_REPROCESSING_ADMISSION_CONTRACT_DRAFT.md)·
[수명안](https://github.com/refinvest-dev/context/blob/7947e025abd41cb28f6e34d0632d3e6f7297b326/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION_DRAFT.md)을 연결한다.
[채택 정책](workflow-policy-decisions.md)·[WFP](workflow-persistence/queries-and-admission.md)·[검토 기록](../../engineering/WORKFLOW_ADMISSION_CONTRACT_REVIEW.md)을 함께 읽는다.
원칙은 재승인 대상이 아니다. wire는 DRAFT/runtime false이며 receipt 수명 수치/보존 방식은 명시 선택 대기다.

## 요청 의도·facts·decision

| 계약 역할 | Go 설계 의미 |
|---|---|
| request descriptor | 원 profile/namespace·Book/exact source·type/outputs/effective publish·reason/명시 parent·full 요청 Target/Config의 의미 비교 |
| verified facts/evidence | 실제 확인 source/profile/pin·정상 부족 근거·원 decision. client hash/일부 사실을 full execution으로 취급하지 않음 |
| 정상/RecordedFailure | 완전 pin·정확 Run/decision·필요 logical/execution/원자 claim. nullable ID로 absence/UNKNOWN을 표현하지 않음 |
| No-Run | 원 descriptor·확정 정상 pin 부족/evidence·원 거절 code/시각/audit. Run/attempt/Dispatch·fake logical family 없음 |

same-key는 원 descriptor를 비교한다. source Analysis omitted/null·publish omitted/true만 원 profile의 정의대로 처리하고,
금지된 null/중복/추가 field·coercion·unused Target component를 임의 정규화하지 않는다. Decimal/배열은 기존 VO 의미를 따른다.
reason/parent 차이는 same-key conflict이며 cross-key reason 수렴은 권한/audit·원 Run.reason 보존 조건이다.
new binding hash·raw JSON equality·generic map/interface{}로 verified/unverified를 섞지 않는다. req/res·C/Q/Result·Domain/View/row는 구분한다.
full 실행 입력을 요구하는 Domain New/Restore에 부족 evidence·빈 hash/가짜 lineage를 전달하지 않는다.

## No-Run422와 mapper

`UnpinnedSourceRejectionV2Draft`는 code/message/traceId/retryable의4개 non-null required field만 허용한다.
code는 `REPROCESSING_SOURCE_PIN_UNAVAILABLE`, retryable은 false다. Run/receipt ID·details는 허용하지 않는다.
admit422만 RecordedFailure와 oneOf로 구분하며 RecordedFailure code에서 Run ID를 빼는 기존 fallback은 계속 거절한다.
No-Run code에 Run ID를 붙이거나 Query/cancel/다른 status에서 이 code/variant를 반환하지 않는다.

Application은 확정된 업무 decision을 반환하고 inbound가 profile의422·safe code/message/현재 trace로 매핑한다.
같은 key replay도 현재 authority/owner/Guard가 우선하며 current traceparent 전파는 원 receipt trace 복사와 구분한다.
원202/현재FAILED·기록410/422·No-Run은 원 decision이 다르다. current state·nil RunID/단일 bool로 복원하지 않는다.
정확 Go discriminant/struct/method는 구현 상세에서 정하되 잘못된 decision/Run 조합을 생성/복원 단계에서 거절한다.
No-Run code는 새로운 generic error catch-all이 아니다. 일시 registry/DB 오류·저장 손상·UNKNOWN을 변환하지 않는다.

## 분류 우선순위·Tx

현재 service/위임/Member·strict 입력/권한/존재 숨김 → known-key 원 descriptor/decision 복구 → 새 요청의 source/profile/parent 자격 →
확정 정상 legacy pin 부족은 No-Run → full pin이 있으면 target/config/지원/compatibility·logical/exact execution 검증으로 구분한다.
source 부족이 독립 evidence로 확정되면 불필요한 Compute/registry eligibility I/O를 수행하지 않는다. 이것이 target 가용성/정합성을 승인한 것은 아니다.
원인 자체가 불명·기술 오류인데 정상 부족으로 삼키지 않는다. 복수 실패에서 단계/근거를 잃지 않는다.

No-Run decision/mapping도 같은 실제 Tx의 원 namespace fence·현재 Guard·source/evidence incarnation과 결속하고 commit 확인 후 반환한다.
Workflow는 같은 Tx의 Record/Analysis 공개 능력으로 facts를 조율하며 별도 Aggregate/table·engine을 소유하지 않는다.
Record가 원 mapping/decision·소유권/Guard의 권위이며 Analysis 내부/row를 import하지 않는다. 외부 I/O는 Tx 밖이다.
명시 retry parent가 있으면 접근·정확 FAILED/chain·원 effect·single successor 검증을 먼저 적용하고 No-Run으로 우회하지 않는다.
일반 Update/upsert나 먼저 commit한 receipt 예약이 원자 admission을 대신하지 못한다.

command의 descriptor 비교/claim/decision 저장·effect 조정은 Store/작은 능력, 순수 status/View는 Reader다.
GET에서 repair/Compute poll·receipt를 생성하지 않는다. 최소 매핑을 읽기 위한 새 public endpoint도 만들지 않는다.
기존 SQL NULL을 typed ID0이나 정상 Replay로 반환하지 않는다. 저장 profile/evidence decoding 이상은 신규 입력400/No-Run422와 별도다.

## 원 key·UNKNOWN·복구

No-Run은 같은 key·동일 descriptor에서 원 거절을 replay한다. 나중에 source evidence가 생겨도 그 key를 실행에 재결속하지 않는다.
별도 승인 복구 뒤 새 key의 정상 admission에서는 완전 pin·실제 logical active/success·정확 execution을 확인한다. No-Run을 FAILED retry parent로 쓰지 않는다.
원202/기록실패·commit UNKNOWN을 새 No-Run으로 덮지 않는다. commit 확인 전 callback Result는 확정 receipt가 아니다.
[ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 원 fence/권위 DB·유한 recovery를 따르고 SELECT miss·HTTP 취소·replica 결과로 미접수를 단정하지 않는다.
post-commit projection 실패·브라우저 abort가 새 Dispatch나 자동 cancel을 만들지 않는다. 작업 deadline/attempt는 HTTP replay와 별도다.
errors.Is/As·wrapping/원인 분류를 유지하고 error string으로 business/UNKNOWN을 판정하지 않는다. Tx capability/취소 Context를 callback 밖에 보관하지 않는다.

## 수명 선택과 적용 gate

수명안의 상세30일+최소 매핑 Book 수명은 **선택 대기**다. 질문의 기본 선택/답변 부재를 승인으로 해석하지 않는다.
최소 매핑은 key만 남긴 marker가 아니라 원 request 비교·reason/audit·decision replay에 필요한 자료다. 필수 자료까지 지우고 새 실행을 허용하지 않는다.
Book/Member/source 삭제·현재 Guard/closure·backup restore·삭제 뒤 key 재사용 경계는 수명 계약에서 확정한다.
No-Run을 Run count에 가산하거나 Audit180일/최소24h를 새 receipt TTL로 자동 적용하지 않는다. raw-only와 Book 전체 삭제를 구분한다.
선택이 완료되기 전 cleanup/TTL·receipt 보관 예외/운영 활성화는 구현하지 않는다.

Context 정적 검사는 닫힌 No-Run branch·기존 Run 참조·다른 status/operation 금지·위험 변이를 검사한다.
이를 source 정상성/commit·현재 authority·SQL/경합/UNKNOWN·retention/삭제·Core/Web decoder·Compute·새 E2E 증거로 보지 않는다.
기존 WR-DRAFT-01~14/WR/WF/WUC/WFP를 사용하며 새 업무 코드는 이번에 작성하지 않는다. 필요한 계약/수명·legacy/consumer 정합과 실제 수용 후 명시 범위에서 구현한다.
