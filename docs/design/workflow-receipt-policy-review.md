# Workflow 원 admission receipt 논의 연결

> **2026-11-15 채택 후속:** [현재 채택 정책](workflow-policy-decisions.md)·[기록](../../engineering/WORKFLOW_POLICY_ADOPTION_REVIEW.md)이 우선한다.
> 아래는 채택 전 검토/당시 source·미확정 상세다. 과거 미채택 표기로 이번 명시 채택을 취소하지 않는다.
> exact 계약·수명/삭제·profile/legacy는 관련 구현 전 문서 설계로 확정하며 새 업무 구현/활성화는 별도다.

## 채택 전 검토와 남은 상세


상태: **③ 미채택 후보 연결**, Context [PR](https://github.com/refinvest-dev/context/pull/70) `79903877a99a4c9c35f8136098fecb9b2431270f` 기준.
[제품 후보](https://github.com/refinvest-dev/context/blob/79903877a99a4c9c35f8136098fecb9b2431270f/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_POLICY_DRAFT.md)·[② binding](workflow-binding-policy-review.md)·
[저장 admission](workflow-reprocessing-storage/admission-and-identities.md)·[WFP](workflow-persistence/queries-and-admission.md)·
[검토 기록](../../engineering/WORKFLOW_RECEIPT_POLICY_REVIEW.md)을 함께 읽는다. ①~③의 채택/업무 구현은 별도다.

## 세 수명과 계층

| 경계 | Go 책임/주의점 |
|---|---|
| request mapping/원 decision | Record가 owner/operation/key·원 profile/binding/pin·request audit·정확 Run/decision 참조를 소유. 같은 key를 retry successor로 이동시키지 않음 |
| 현재 Run | Record의 업무 전이·현재 state/progress/failure·child publication decision. 최초202를 현재FAILED 때문에422로 바꾸지 않음 |
| HTTP projection | inbound/relay가 원 contract profile의 접수 종류와 현재 승인 View·새 trace·safe message/header를 구성. HTTP DTO/status를 Domain에 영속화하지 않음 |

Workflow는 같은 실제 Tx에 참여하는 Record/Analysis 공개 능력을 조율하며 자체 receipt Aggregate/table·engine을 소유하지 않는다.
Record는 Analysis 내부 모델/Store를 import하지 않는다. Source 검증 facts와 원 decision/Run 참조는 불변 값으로 전달한다.
Compute ACK Outbox/고정 ACK body와 public admission receipt는 수명/계약이 다르다. 공통 Receipt 부모로 묶지 않는다.
실제 소비자가 필요한 작은 능력/함수와 module.go 조립을 유지하고 미사용 BaseReceipt·모든 Use Case용 인터페이스를 만들지 않는다.

## 접수·수렴·replay

| 상황 | 제안에 따른 처리 |
|---|---|
| 원202 뒤 현재FAILED/CANCELLED/COMPLETED | 원 admission 종류202·같은 Run·현재 승인된 View. 새 dispatch/latest 부작용 없음 |
| 기록410/422 | commit된 business rejection decision·정확 FAILED Run을 원 profile로 재현. 현재 Guard 우선 |
| 다른 key·exact active/success 수렴 | 원 Run을 사용하되 새 요청의 binding/reason/접수 시각·receipt를 같은 admission Tx에 결속 |
| 다른 key·exactFAILED·명시 retry 없음 | 검증된 원 admission 종류를 계승하는 Context 미채택 권장안. 현재FAILED만으로 원202/410/422를 추정하지 않음 |
| 새 명시 retry | ②의 exact parent/chain·단일 successor·effect 해소를 검증. 부모 key/Run.reason·receipt는 불변 |

공유 Run/decision 근거와 요청별 audit를 나눈다. 새 mapping에 기존 request reason/접수 시각을 복사해 원 요청을 위조하지 않는다.
원202 뒤 실패한 Run과 접수 당시 기록된 실패 Run을 현재FAILED 하나로 구분할 수 없으므로 원 decision evidence가 필요하다.
기존 Generic Idempotency Store의 nullable resource_id만으로 이를 복원하지 않는다. 원 이력 부재를 확인한 범위는 불필요한 이관을 만들지 않는다.
권한/Guard 거절 시 현재 오류가 우선하며 기록된 Run ID·원 오류가 resource 존재를 노출하지 않도록 한다.

## Go의 Result·오류·NULL

API req/res·Command/Query/Result·Domain/원 decision·View·persistence row를 구분한다.
저장 row의 SQL NULL은 유효한 typed ID0/Replay가 아니다. 포인터 nil/zero로 미확인·미접수·접수 거절을 모두 표현하지 않는다.
정확 Go 타입/필드명은 소비자 구현 때 정하되 불가능한 decision/Run 조합을 생성/복원 시 검증한다. 범용 map/interface{}로 의미를 감추지 않는다.
DB에서 복원한 원 profile/pin/decision 손상을 Domain 신규 입력 오류나409로 번역하지 않는다.

durable business rejection은 commit할 업무 decision이고 실제 저장/권위 오류는 rollback할 error다.
유효한 outcome을 반환한다는 이유로 저장 error를 무시하지 않으며, 기록 rejection을 일반 callback error로 반환해 기록을 지우지 않는다.
callback 안의 임시 Result는 아직 committed receipt가 아니다. Runner 성공 확인 뒤에만 확정 Result를 반환한다.
에러 원인은 wrapping/typed classification과 errors.Is/As 규약으로 보존하고 문자열 비교로 known-abort/UNKNOWN을 결정하지 않는다.
실제 type 추가·함수·Store/HTTP/Worker 코드는 이번에 작성하지 않는다.

## Tx·Reader·post-commit projection

일반 신규의 Run/Dispatch/intent·request mapping/decision, 기록 rejection의 FAILED Run/decision·mapping은 같은 실제 Tx에서 저장한다.
수렴 mapping도 원 logical/execution/현재 Guard·원 decision을 확인한 동일 admission 경계에 결속한다.
일반 Update/upsert·별도 'receipt 예약' commit이 Admission/BindOnce/Publication을 우회하지 않는다.
기존 전체 lock graph/Tx-bound 참여를 따르며 새로운 SQL/잠금 순서를 선제 채택하지 않는다.

command 로드/claim/recovery는 Store/전용 업무 능력, 순수 status/Run projection은 Reader 책임이다.
재시도될 command가 있다는 이유로 Get/List를 claim/repair·Compute poll로 바꾸지 않는다.
committed read-only replay와 신규 admission mutation을 구분한다. 필요한 fence/effect 조정은 command/recovery 경로에서 수행한다.
현재 View를 후속 read snapshot에서 구성한다면 현재 권위/Guard와 related state의 일관성을 다시 확인한다.
post-commit 조회/직렬화 실패가 원 Run/receipt를 rollback시키거나 새 Dispatch를 만들지 않는다. 같은 key로 원 decision을 복구한다.
실제 commit 뒤 capability/Tx Context를 보관해 mapper/비동기 조회에서 재사용하지 않는다.

## Context·timeout·UNKNOWN

[ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 known-abort/UNKNOWN·독립 유한 cleanup/recovery 규칙을 따른다.
commit 응답 유실이나 replica/새 connection SELECT miss는 rollback 확정이 아니다. 원 request key/binding·권위 DB·동일 fence로 조정한다.
Go context.Canceled/DeadlineExceeded만 보고 이전 Tx의 접수 여부를 결정하지 않는다. 취소된 요청 Context를 재사용하지 않는다.
별도 recovery 작업은 유한 budget/claim/current authority가 필요하며 Background로 무제한 goroutine을 시작하는 규칙이 아니다.
API 응답 timeout과 장기 실행 deadline·Worker lease는 별도다. same-key replay로 장기 deadline·attempt를 연장하지 않는다.
브라우저 abort/응답 전송 실패 뒤에도 commit된 작업은 유지되며 durable cancel은 별도 권한/Use Case다.

현재 관측 문맥은 이번 요청의 유효한 traceparent 등 전달 규칙을 따르며 원 admission trace를 응답에 복사하지 않는다.
이는 매번 무조건 새 trace root를 만들라는 뜻이 아니다. 원 profile에 따라 safe code/오류 의미를 보존한다.
Core/Gateway relay는 내부 service/위임 실패와 브라우저 인증 오류를 구분한다. raw request/root·credential·locator/token을 receipt/log/error에 넣지 않는다.
정확 relay/status/header·현재 권위/Member-commit 선형화는 기존 consumer/authority gate로 남긴다.

## 보관·legacy·수용

최소24h transport record와 Aggregate 수명 동안의 logical mapping 보존을 구분한다.
mapping 정리 뒤에도 약속한 replay/중복 방지를 복구할 최소 evidence가 필요하지만 무기한 body/key 보관이나 새 TTL을 도입하지 않는다.
삭제 뒤 normal resource replay·request control·최소 marker/backup·운영 이관의 정확 범위는 lifecycle 정책에서 확정한다.
정상 legacy source의 pin 부족·원 receipt/profile 불명·일시 저장 오류/손상을 같은 오류로 분류하지 않는다. ④ 계약은 후속이다.

Context의 검토 사례를 기존 WUC-05/WFP-P03/P11/P12·WR-G01/02/07/08/WR-DRAFT-01~14에 연결한다.
원202/현재FAILED·기록410/422·cross-key request audit·부모 key 불변·commit/응답 유실/UNKNOWN·Guard/삭제/TTL/NULL의 실제 수용은 미실행이다.
새 semantic ID·schema/hash/vector·DDL/SQL·runtime을 추가하지 않았다. 기존 기술 Tx/문서 CI는 새 receipt 업무 수용이 아니다.
후속은 ①~③의 정확 채택 범위 확인과 ④ 정상 legacy source의 pin 불명 거절/기록 계약 논의다.


## 후속 ④ source pin

[④ 검토](workflow-source-pin-policy-review.md)는 정상 legacy 형식의 필요 pin 부족·일시 장애/손상·원 receipt/commit 불명을 구분한다.
지원 source 제한과 별도 versioned No-Run 거절을 제안하며 기존422·Run/완전 pin 모델은 유지한다.
원202/기록실패를 새 거절에 재결속하지 않는다. 복구 후 새 key·No-Run이 retry parent가 아님·독립 수명/삭제 조건을 연결한다.
①~④는 미채택이며 통합 채택/보류/수정 결정표와 variant/consumer·수명/운영 수용이 후속이다.
