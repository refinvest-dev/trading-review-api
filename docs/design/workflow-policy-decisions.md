# Workflow 채택 정책과 후속 설계

상태: **①~④ 동작 원칙 채택 반영**, 2026-11-15. Context [PR](https://github.com/refinvest-dev/context/pull/73) `553591031331e253e063e6bef6f6a1bd5d8823b8`의
[정본 정책](https://github.com/refinvest-dev/context/blob/553591031331e253e063e6bef6f6a1bd5d8823b8/docs/TRADING_REVIEW_REPROCESSING_POLICY.md)·[ADR-080](https://github.com/refinvest-dev/context/blob/553591031331e253e063e6bef6f6a1bd5d8823b8/docs/DECISIONS.md#adr-080--trading-review-reprocessing-policy-adoption)을 따른다.
권고안에 대한 사용자의 명시 승인이다. 과거 미채택 기록보다 이 범위가 우선하며 ADR-079 전체·다른 DRAFT·미결 schema/code/TTL·업무 구현/활성화까지 승인된 것은 아니다.
[검토 기록](../../engineering/WORKFLOW_POLICY_ADOPTION_REVIEW.md)과 [구현 전 설계](../../engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)를 함께 읽는다.
개별 [①](workflow-identity-policy-review.md)·[②](workflow-binding-policy-review.md)·[③](workflow-receipt-policy-review.md)·[④](workflow-source-pin-policy-review.md)는 과거 검토/상세다.

## 상세는 언제 확정하는가

| 시점 | 범위 |
|---|---|
| 관련 업무 구현 전 문서 설계 | exact schema/code·required/nullable·request/receipt/오류 의미·수명/삭제/key 재사용·profile/legacy·Tx/Guard/오류 복구 의미 |
| 상세 설계·구현 검증 | 실제 table/FK/unique/index·SQL/EXPLAIN·잠금/경합·Port 능력. 원자성 경계는 선행 확정, 물리 방식은 검증 결과로 조정 |
| 구현 중 | struct/함수/파일·내부 helper. 계약/권한/수명/오류 의미 변경이면 정본 설계를 먼저 갱신 |

외부/보관/멱등성 계약을 구현 편의로 즉흥 결정하지 않는다. 모든 내부 상세를 코딩 전에 고정하는 것도 아니다.
새 hash 문자열/null 규칙은 신규 root 표현에 적용하며 원 legacy key/ID/hash·dedup은 보존한다.

## 채택 정책과 Go 적용 경계

| Context 채택 범위 | Go가 유지할 경계 |
|---|---|
| 채택한 설계 원칙 | typed owner/Book facts·구분된 request/logical/execution·원 admission/요청별 audit·원인 분류. 원칙 채택; 새 타입/업무 구현 승인은 아님 |
| 신규 hash bytes/legacy 적용 | 원 key/profile/ID/hash·기존 dedup 보존. serializer·Go JSON tag 변경 전 exact recipe/vector/이력 확인 |
| reason/FAILED 수렴 | request별 audit·원 Run.reason·원 decision 근거·parent chain/effect를 보존. current state만으로 원 HTTP 종류를 추정하지 않음 |
| No-Run/수명 | 별도 versioned 계약·comparison evidence·retention/삭제·consumer 검증 전 기존422 Result의 RunID nil/0 fallback 금지 |
| 명시 구현/수용 | 실제 소비자/범위 확정 전 공통 부모·Hasher·receipt table/CRUD·HTTP/Worker를 생성하지 않음 |

새 source type/Run status·public endpoint·migration·일반 Update/upsert로 정책 차이를 숨기지 않는다.
Record는 owner/Scope Guard·Generation/Tombstone·ReprocessingRun/원 request 의미의 최종 권위이며 Analysis 내부를 import하지 않는다.
Analysis는 공개 source/실행 능력, Workflow는 같은 Tx의 상위 application 조율이다. 자체 policy Aggregate/engine을 만들지 않는다.
실제 소비자별 작은 인터페이스/함수·module.go/공개 Facade 조립·nested internal 경계를 유지한다.

## request intent·검증 facts·실행 identity

통합 표의 보완 권고는 full binding을 한 개의 범용 struct/JSON equality로 구현하지 않도록 하는 것이다.

| 역할 | 의미 | 금지 |
|---|---|---|
| 원 request intent | exact pointer/type/outputs/publish/reason/명시 parent·원 profile/default 의미 | 현재 default로 원 요청을 다시 만들기 |
| 검증된 facts/evidence | source/target/config의 확인된 pin·원 decision·정상 부족 근거 | nil/zero를 정상 없음·미확인·손상에 공통 사용 |
| 실행 identity/binding | 계약이 요구한 완전 pin·logical/exact execution·current eligibility | request-only/부분 facts를 실행 가능한 Domain 입력으로 전달 |

No-Run 후보의 evidence를 저장할 수 있다는 이유로 source hash/lineage를 가짜로 채우거나 논리 family를 생성하지 않는다.
Go 표현은 실제 소비자가 필요로 할 때 설계한다. generic map/interface{}·reflect.DeepEqual·새 binding hash를 선제 도입하지 않는다.
absence/presence·Decimal/ID·profile 비교는 정본 VO 의미를 따르고 raw JSON default·omitempty/float64 왕복으로 identity를 바꾸지 않는다.
req/res·C/Q/Result·Domain·View/row를 분리한다. source가 과거 profile에서 정상이었는지와 새 Domain Restore의 필수 불변식은 별도다.

## 세 경로의 원 decision

| 경로 | 원자 decision/참조 | 적용 조건 |
|---|---|---|
| 정상 admission/기존 active·success 수렴 | request별 mapping/audit·Run/decision·필요 Dispatch/lineage | 원/현재 권위·완전 pin/비교·중복 effect 방지 |
| pin 확정 business rejection | WP02 FAILED Run·원410/422 의미·mapping | 실제 pin/원 failure 근거·commit 확인. 원칙 채택; 정확 wire/모델은 후속 설계 |
| 정상 legacy pin 부족 | versioned No-Run request/거절 evidence·mapping 후보 | 새 variant/비교 모델·수명/삭제·consumer 결정 전 활성화 금지 |

셋째 경로는 둘째의 RunID를 nil로 바꾼 구현이 아니다. 같은 key의 원202/기록실패를 새 No-Run에 재결속하지 않는다.
다른 key의 동일FAILED 수렴은 채택된 규칙이다. 적용 시 원 admission 근거·request audit/profile·현재 권한을 반드시 확인한다. currentFAILED만으로202/410/422를 선택하지 않는다.
No-Run은 FAILED parent가 아니다. 복구 뒤 새 key의 정상 admission에서 실제 pin/logical active/success·exact execution을 검증한다.
retry parent를 equality에서 제외해도 exact FAILED/chain·이전 effect·현재 권한·단일 successor 검증은 생략하지 않는다.

## Tx·오류·수명

[ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 same actual Tx/Tx-bound 참여를 따른다.
request fence/Guard 뒤 원 request 비교·source evidence incarnation·decision/mapping/Run 관계를 같은 DB decision으로 결속한다.
lock/CAS/Member-commit 전체 graph의 실제 검증 전 새 잠금 순서·schema 제약을 채택했다고 표시하지 않는다.
command Load/claim/원 decision 기록은 Store/필요 capability, 순수 projection은 Reader다. 조회에서 repair·Compute poll·receipt 생성 금지.
외부 Compute/Storage는 Tx 밖이다. callback 임시 outcome은 committed receipt가 아니며 post-commit projection 실패가 새 실행을 만들지 않는다.

technical error/저장 손상·현재 권한 거절·확정 business decision·commit UNKNOWN을 나눈다. 원 error/cause를 wrapping/typed 분류로 보존한다.
UNKNOWN은 원 key/effect/권위 DB·동일 fence로 조정한다. SELECT miss·취소된 HTTP Context·nullable ID는 rollback/미접수 증거가 아니다.
유한 recovery Context/claim과 원 요청 trace·현재 전송 문맥을 구분하고 goroutine/Tx-bound capability를 callback 밖에 보관하지 않는다.
원 접수202/기록410/422·현재 Run View·현재 Guard/trace를 나누며 same-key replay가 장기 deadline/업무 attempt를 연장하지 않는다.

No-Run receipt에는 Run 수명에 의존하는 보존 규칙을 그대로 사용할 수 없다. 최소24h를 자동 삭제/무기한 body 보관으로 해석하지 않는다.
정확 retention/삭제 marker·Member/Book purge·backup·key 재사용 경계는 제품/운영 결정 조건이다. 새 TTL/보관 예외를 만들지 않는다.
원 source/ID/hash/createdAt·provenance와 raw-only/Book 삭제 차이를 유지한다. 자동 repair·raw/backup 복원·가상 Session으로 pin을 채우지 않는다.

## 결정 후 작업/수용

1. ADR-080의 명시 채택 범위를 적용한다. 채택한 원칙을 다시 승인받지 않으며 지원 source/profile·미결 상세는 별도로 확정한다.
2. request intent/facts·variant/code·원 receipt/수렴·No-Run 수명/삭제를 소유 계약에서 보완하고 필요한 versioned schema/예제/vector를 작성한다.
3. Go는 exact commit의 DTO→C/Q/Result·비교/오류/Store 경계를 대조한다. Core/Web relay·legacy 이력/bytes·Compute child 지원과 실제로 맞춘다.
4. Context 최신 snapshot/marker·sync를 확인한다. Web 포함 E2E 전 integration `-IncludeWeb` 필수이며 Go는 현재 고정 링크를 소비한다.
5. 명시 범위만 구현하고 기존 WUC/WFP·WR/WF/TR-ACC에서 실제 권위·SQL/경합/UNKNOWN·child/private/삭제/수명·운영 인계를 검증한다.

기존 WR-DRAFT-01~14·WR/WF gate를 재사용하며 새 semantic test ID/실행 결과는 만들지 않았다.
관련 구현 전 문서 설계에서 request intent/facts·No-Run schema/code/수명·원 receipt/수렴 계약을 확정한다. 새 업무 구현 전환은 별도다.


## Request/receipt·No-Run 상세 계약 후속

[Admission 상세안](workflow-admission-contract.md)·[기록](../../engineering/WORKFLOW_ADMISSION_CONTRACT_REVIEW.md)은
원 descriptor/facts·No-Run422 전용 code/schema와 기존 RecordedFailure·현재 Guard/Tx/UNKNOWN을 구체화한다.
ADR-080 원칙은 채택 상태를 유지한다. 수명안의 상세30일+최소 Book 매핑은 명시 선택 대기이며 wire/consumer·실제 수용·업무 구현은 별도다.


## ADR-081 receipt 수명 확정

[Admission 수명 연결](workflow-admission-contract.md)·[기록](../../engineering/WORKFLOW_RECEIPT_RETENTION_REVIEW.md)은
최소 원장 Book 수명·진단30일·삭제 후 최소 차단180일을 명시 확정했다. 과거 선택 대기는 현재 승인을 취소하지 않는다.
원장 purge와 key 예약 공백 금지·owner+operation 재사용 차단·최소 control 자료/보장 종료를 적용하며 실제 저장/보안/cleanup·경합/복원·업무 활성화는 별도다.
