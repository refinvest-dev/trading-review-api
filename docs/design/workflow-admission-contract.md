# Workflow request/receipt·No-Run 계약 연결

상태: **ADR-080 후속 구현 전 계약 설계**, 2026-11-15. Context [PR](https://github.com/refinvest-dev/context/pull/74) `7947e025abd41cb28f6e34d0632d3e6f7297b326`의
[admission 상세안](https://github.com/refinvest-dev/context/blob/7947e025abd41cb28f6e34d0632d3e6f7297b326/docs/TRADING_REVIEW_REPROCESSING_ADMISSION_CONTRACT_DRAFT.md)·
[수명안](https://github.com/refinvest-dev/context/blob/7947e025abd41cb28f6e34d0632d3e6f7297b326/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION_DRAFT.md)을 연결한다.
[채택 정책](workflow-policy-decisions.md)·[WFP](workflow-persistence/queries-and-admission.md)·[검토 기록](../../engineering/WORKFLOW_ADMISSION_CONTRACT_REVIEW.md)을 함께 읽는다.
원칙은 재승인 대상이 아니다. wire는 DRAFT/runtime false이며 receipt 수명·삭제/key 차단은 아래 ADR-081에서 확정됐다.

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

## ADR-081 확정 수명·삭제·key 차단

Context [정본](https://github.com/refinvest-dev/context/blob/13f6093eae21b245b0f6e8a4563c6652930cdff4/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md)·[ADR-081](https://github.com/refinvest-dev/context/blob/13f6093eae21b245b0f6e8a4563c6652930cdff4/docs/DECISIONS.md#adr-081--trading-review-reprocessing-receipt-retention)과
[검토 기록](../../engineering/WORKFLOW_RECEIPT_RETENTION_REVIEW.md)을 따른다. 사용자의 명시 승인이며 과거 선택 대기를 이유로 재승인받지 않는다.

| 데이터 역할 | 확정 clock/종료 |
|---|---|
| 최소 request/decision 원장 | Book 수명. 관련 source/Book/Account/Member 명시 삭제 우선 |
| 상세 진단 | 최초 영속 decision+P30D. 원 비교/감사/decision 근거 중 필수 자료는 원장에 남김. replay/조회로 연장 금지 |
| 삭제 후 최소 차단 | 기존 삭제 control 완료/복구+P180D. 미완료/FAILED 삭제는 완료/복구 전 차단 만료 금지 |

기간은 authoritative UTC decision/control 시각을 기준으로 하며 Book 표시 timezone/현재HTTP시각으로 재계산하지 않는다.
P30D/P180D는 정책이고 cleanup batch/주기와 다르다. 임의 .env로 보관 기간을 바꾸거나 원 pinned policy를 rewrite하지 않는다.
세 역할을 세 Aggregate/table·BaseReceipt로 강제하지 않는다. Record가 원 request/decision/control 권위를 소유하고 Workflow는 기존 Tx-bound 능력만 조율한다.

### namespace 예약 공백 없는 삭제 전환

현재 Guard로 삭제 commit 즉시 접근/late effect를 차단한다. 원장/진단 purge 전 해당 key의 최소 차단이 이어져야 하며 잠시 key가 풀리는 전환을 허용하지 않는다.
거대한 key 목록을 한 Tx/heap으로 처리하지 않는다. 기존 mapping/control 결속·bounded workset/worker 전환과 같은 실제 방식을 저장 설계에서 검증한다.
source/Book Guard·request namespace fence·삭제 control/CAS가 모든 writer에서 같은 규칙을 따르도록 하고 전용 Store 능력/원자 decision을 일반 Update/upsert로 우회하지 않는다.

차단은 owner+operation namespace의 기존 key에 적용한다. Book을 namespace에 넣지 않으며 차단 유효 중 다른 Book의 재사용도 기존 conflict 의미다.
현재 target이 삭제/foreign이면 기존404/410 등 비노출/삭제 판정이 우선한다. 과거 receipt/scope를 error details로 노출하지 않는다.
차단 정보는 최소 key 참조·scope/control/expiry 결속만 보관하며 원 request/Config·금융 payload·진단/Run 결과의 추가180일 보관이 아니다.
정상 receipt Reader/replay에 쓰지 않고 삭제된 Book/Member row가 없어도 control lookup이 가능해야 한다. 실제 key 표현·암호화/rotation·FK/보안은 구현 전 구체화한다.

정당한180일 만료 뒤에는 과거 key 보장 범위 밖이다. client는 새 요청마다 새 key를 사용한다.
expiry/SELECT miss만으로 live/UNKNOWN key를 해제하지 않는다. 실제 삭제/복구 control·원 fence/권위·기존 logical 중복 방지를 확인한다.
삭제된 ID 재할당·backup/late write로 원 receipt·만료 진단·해제 key를 부활시키지 않는다. backup 최대30일·quarantine·tombstone 재적용을 따른다.

Raw-only는 retained Ledger/Analysis/Book 원장을 일괄 purge/무효화하지 않는다. No-Run을 Run count에 가산하지 않으며 receipt 자료/차단 전환을 삭제 closure에 포함한다.
상세30일/차단180일 경과는 cleanup/실제 부재·삭제 COMPLETED의 증거가 아니다. 실제 작업·checkpoint·verified absence를 구분한다.

### 남은 구현/수용

수명/삭제/key 차단 정책은 확정됐다. 최소 descriptor·필수 근거/감사 분류·control/key 표현·부모 purge 후 lookup·clock/전환/CAS·bounded cleanup·실제 부재/backup restore를 구현 전 설계/검증한다.
기존 WR/WF/TR-ACC/WUC/WFP에30일 경계·replay 비연장·원장 보존·삭제/전환 중 key 재사용·180일/FAILED/복원·late admission 사례를 연결한다.
새 schema/hash/vector·SQL/TTL/cleanup·Go Store/HTTP/Worker는 추가하지 않았다. 업무 구현/운영 활성화는 명시된 범위와 실제 수용에 따른다.

## 후속 저장·전환 상세

[receipt 저장·Tx·cleanup](workflow-receipt-storage/README.md)·[기록](../../engineering/WORKFLOW_RECEIPT_STORAGE_REVIEW.md)에
Record 소유 예약/header·원장/진단/최소 차단·Reader/Store·key-first 전환·incarnation/claim/control CAS·180일 해제/restore를 연결했다.
ADR-080/081·No-Run wire/code·원 hash/vector를 바꾸지 않는다. 최소 원장은 단순 marker가 아니며 retired 차단은 정상 replay 자료가 아니다.
상세는 구현 전 기술 우선안이고 새 SQL/Store/cleanup/HTTP/Worker 구현·실제 경합/부재/복원 성공은 아니다.

## 원장 필드·witness·보호 표현 상세

[descriptor/decision](workflow-receipt-storage/descriptor-and-decision.md)에 V2 DRAFT request·full Target/Config 경로와 원 admission 저장 의미를 명시했다.
[witness/진단](workflow-receipt-storage/witness-and-diagnostics.md)·[key/control](workflow-receipt-storage/key-and-control-protection.md)은 필수 근거의 동수명·진단 allowlist와 최소 key 보호/정비 회전을 구분한다.
[codec/legacy](workflow-receipt-storage/legacy-and-codec.md)는 nested extension·정확 상한/동등성·원 이력 근거 gap을 기록한다. Go가 허용 입력을 조용히 버리거나 새 validation/No-Run fallback을 만들지 않는다.
원 code/schema·logical/Compute hash·ADR-080/081 기간은 유지한다. 이번 변경은 문서 기술 우선안이며 업무/crypto/SQL·실제 수용은 별도다.

## profile 후보·물리 SQL 연결

[계약 경계](workflow-receipt-storage/contract-boundaries.md)는 [Context ADR-082 채택 정책](workflow-request-profile.md)을 연결한다. 정확 wire/registry·consumer·실제 수용은 별도다. 현재 nested 허용/형식·오류를 Go가 독자 변경하지 않는다.
[물리 모델](workflow-receipt-storage/physical-model.md)·[SQL/잠금](workflow-receipt-storage/sql-and-lock-plan.md)에 같은 실제 Tx의 profile/namespace fence·slot/lookup/원장·Guard/control·전환/해제 후보를 정리했다.
설명용 SQL은 실행하지 않았으며 실제 FK/전체 writer·legacy/UNKNOWN/복원 수용과 명시 업무 구현 전환은 별도다.
