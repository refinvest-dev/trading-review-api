# Workflow OpenAPI 정적 후보 연결

> **2026-11-16 wire 후속 설계:** [고정 profile·오류·원문 중계 계약](workflow-request-wire-contract.md)이 해당 상세의 현재 기준이다.
> 아래는 고정 source/과거 조사·미결 업무 범위를 포함한다. 신규 Request* schema/registry 설계 확정과 실제 runtime/consumer 수용은 구분한다.

상태: **구현 전 계약 검토**, ADR-079/WP01~04 미채택. [Context PR](https://github.com/refinvest-dev/context/pull/66)의 `dfbd950d5f3f5dedf88e3780feca35e08ed57665`를 고정 참조한다.
이 Go 변경은 Markdown뿐이다. 새 DTO/Store/Use Case/HTTP/Worker·migration을 구현하거나 Context 정책을 채택하지 않는다.

## 읽을 source

| 고정 Context source | Go에서 확인할 내용 |
|---|---|
| [검토 문서](https://github.com/refinvest-dev/context/blob/dfbd950d5f3f5dedf88e3780feca35e08ed57665/docs/TRADING_REVIEW_REPROCESSING_OPENAPI_DRAFT.md) | 강화한 후보·기존 차이·실제 정적 검사와 미실행 |
| [public OpenAPI](https://github.com/refinvest-dev/context/blob/dfbd950d5f3f5dedf88e3780feca35e08ed57665/openapi/drafts/trading-review-reprocessing-public.yaml) | 4개 operation·C/Q 입력 후보·명시 Run/Error/Difference·synthetic 예제 |
| [internal OpenAPI](https://github.com/refinvest-dev/context/blob/dfbd950d5f3f5dedf88e3780feca35e08ed57665/openapi/drafts/trading-review-reprocessing.yaml) | 내부 4개 operation·service AND 위임·별도 audience/scope·public relay |
| [정적 검사기](https://github.com/refinvest-dev/context/blob/dfbd950d5f3f5dedf88e3780feca35e08ed57665/scripts/verify-trading-review-reprocessing-draft.py) | registry/refs/schema·NULL 제약·예제 참조·거절 변이의 검사 범위 |
| [HTTP registry](https://github.com/refinvest-dev/context/blob/dfbd950d5f3f5dedf88e3780feca35e08ed57665/docs/TRADING_REVIEW_WORKFLOW_HTTP_DRAFT.md)·[DTO](https://github.com/refinvest-dev/context/blob/dfbd950d5f3f5dedf88e3780feca35e08ed57665/docs/TRADING_REVIEW_WORKFLOW_DTO_DRAFT.md) | 기존 삭제 재사용·원 receipt·권위/취소/timeout/trace·기존 대비 제안 |
| [기존 WR gate](https://github.com/refinvest-dev/context/blob/dfbd950d5f3f5dedf88e3780feca35e08ed57665/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_ACCEPTANCE_DRAFT.md) | WR-DRAFT-01~14는 semantic 미실행, 소비자/legacy·업무 수용/인계 대기 |

Go의 [HTTP/DTO 경계](workflow-http-dto-review.md)·[WUC](workflow/usecases.md)·
[WFP Port/SQL](workflow-persistence/README.md)·[통합 판정](workflow-decisions.md)과 함께 읽는다.
Context canonical/current OpenAPI를 새 draft로 교체하거나 sibling을 runtime dependency로 가져오지 않는다.

## HTTP와 C/Q/Result 매핑

| operation 후보 | Use Case | Go 경계 |
|---|---|---|
| requestTradingReprocessingV2Draft → admitOwnerTradingReprocessing | WUC-05 | DTO의 명시 의도/optional presence·typed ID를 Command에 매핑. 소유권·full binding·접수/기록 실패는 Application/Tx |
| listTradingReprocessingRunsV2Draft → listOwnerTradingReprocessingRuns | WUC-07 | BookID·page/size·actor Query → 같은 snapshot의 PageResult, claim/repair 금지 |
| getTradingReprocessingRunV2Draft → getOwnerTradingReprocessingRun | WUC-06 | RunID·actor Query → 현재 owner-filtered RunView. 정상 조회에 private child 금지 |
| cancelTradingReprocessingV2Draft → cancelOwnerTradingReprocessing | WUC-08 | RunID·원 key·actor Command, body 없음. CAS 취소/기존 terminal decision·cleanup 참조 |

public/internal 각 4개만 정의한다. 기존 삭제 4개와 shared status는 Account/Book·Import의 기존 소유 contract/profile을 사용한다.
WUC-09~12 prepare/publish/failure·Worker/operator·Member cascade를 사용자 route로 공개하지 않는다.
Workflow는 Application 조율자이며 Aggregate/table/engine이나 새로운 거대 Facade/Repository를 소유하지 않는다.

HTTP req/res는 inbound adapter, C/Q/Result는 실제 소비자 계약, Aggregate/VO는 Domain, row/SQL은 persistence의 책임이다.
schema 타입을 Domain/DB row로 alias하지 않는다. 모든 Use Case에 새 interface를 강제하지 않으며 작은 소비자 interface/함수 주입 원칙을 유지한다.
command Aggregate Load는 Store, 순수 조회/Projection은 Reader다. 일반 Update로 Admission/BindOnce/FinishFailure/Publication을 우회하지 않는다.

## 요청을 Command로 바꿀 때

- `requestedOutputs`는 필수다. config/sourceAnalysis 존재로 추론하지 않는다. 8개 type/output 조합과 Analysis 포함 여부를 검증한다.
- `publishAsLatest`의 omitted=true·명시 false·명시 null 거절을 구분한다. retry parent는 생략 또는 non-null ID이고, sourceAnalysis는 omitted/null을 허용한다.
- raw JSON 중복 key·추가 필드·type coercion·중복 query와 취소 body 거절은 실제 decoder 작업이다. schema 검사나 `DisallowUnknownFields` 하나로 전부 구현됐다고 보지 않는다.
- opaque legacy/Snowflake ID를 string/typed ID로 보존한다. 모든 resource ID에 Member decimal parser를 적용하거나 float64로 왕복하지 않는다.
- 필요한 target component와 완전 Config는 구조 요건이다. component/version/config의 exact registry·지원 여부·hash·source 관계는 Application 검증이다.
- 사용하지 않는 component·NULL·원 tuple/hash를 일부 삭제/재작성하지 않는다. outputs/publish/retry는 full binding이며 기존 logical SHA root에 임의 추가하지 않는다.
- 새 public version을 이유로 기존 request/cancel namespace를 바꾸지 않는다. retry는 새 key+정확 FAILED parent·동일 binding/단일 successor 조건이며 UNKNOWN/취소를 새 Run으로 바꾸지 않는다.

실제 Go decoder·생성 client의 union/nullable/required·참조 VO 확장 필드·legacy v1 mapping은 미검증이다.
현재 WP01~04를 채택한 Command/Domain enum이 존재한다고 가정하거나 기계적으로 DTO package를 생성하지 않는다.

## AdmissionResult와 HTTP 오류

[WFP admission/receipt](workflow-persistence/queries-and-admission.md)의 phase-aware 결과를 유지한다.
확정 business rejection을 기록하는 WP02 후보는 실패 Run·원 mapping·receipt를 같은 실제 Tx에서 저장한다.
저장을 성공시켜야 하는 business rejection은 callback의 Go error로 반환해 rollback시키지 않고 정상 outcome으로 반환한다.
Commit 성공을 확인한 뒤 mapper가 원 admission 종류에 맞는 HTTP를 렌더링한다. 실제 DML/정합성 오류는 rollback 경로다.

접수 422는 recorded failure 참조가 필수이며 미기록 business rejection fallback이 없다.
접수 410은 현재 삭제/접근 차단의 일반 오류와 확정 source 부재를 기록한 오류를 구분한다.
`reprocessingRunId`는 확정 receipt commit과 현재 owner 접근 승인이라는 전제가 충족된 오류에만 포함한다.
malformed/foreign/auth/UNKNOWN·조회/취소 오류에는 추측 ID/null/0·마지막 Run을 넣지 않는다.
DB commit UNKNOWN은 같은 key/fence와 영속 상태로 복구하며 일반 오류를 기록 완료의 증거로 쓰지 않는다.

원 202 뒤 Run이 FAILED여도 원 admission 종류를 422로 다시 쓰지 않는다. 원410/422도 현재 접근 승인 뒤 원 종류/Run을 복구한다.
Result에 HTTP status/header·browser auth·driver 오류를 넣지 않으며, safe ErrorResponse의 current trace와 저장된 업무 receipt를 분리한다.
현재 Member/Guard는 replay보다 먼저 적용한다. callback/Commit과 응답 사이의 실제 authority 선형화는 WR-G07의 미확정 조건이다.

## 현재 Run projection과 최종 공개

새 후보는 outputs/publish/reason·child IDs/difference/failure/completedAt를 명시 반환한다.
이는 현재 optional schema와의 차이이며 reader가 legacy 결손을 추정해 채우라는 규칙이 아니다.
Run은 6상태로 조회하되 진행 중/실패/취소의 새 child 참조는 NULL이다. private R2/A2 ID·prepared receipt·locator/grant/lease는 반환하지 않는다.
완료 시 Ledger-only R2, pair R2+A2, Analysis-only A2를 최종 공개 decision에서 읽는다. Analysis-only target Revision은 원 source다.
Difference의 필드 이름은 정본을 유지하며 unknown 차이를 0/빈 배열/Hash로 보정하지 않는다. synthetic known-zero 예제는 실행 fixture가 아니다.

schema가 관계를 증명하지 못하는 source/target/lineage/version·current Guard·final publication/CAS·동시 writer는 기존 WUC/WFP 수용으로 검증한다.
private prepare는 PERSISTED ACK가 아니다. 최종 decision/모듈별 disposition/ACK Outbox의 같은 Tx와 commit 뒤 고정 ACK 전송을 유지한다.
실패/취소·원 공개 R1/A1 유지·UNKNOWN/cleanup/actual absence·수명 정책은 이번 wire 후보로 바꾸지 않는다.

## 인증·trace·취소

Core/향후 Gateway service credential AND signed delegation·exact reprocessing audience/scope/caller와
현재 Member·Go Account/Book/source 소속/Guard를 함께 확인한다. Account/Import token이나 reasonCode로 권한을 승격하지 않는다.
Core public 인증/CSRF와 internal service 거절을 구분하며 내부 401을 브라우저 logout으로 그대로 전달하지 않는다.
request Context/JWT를 durable Worker에 저장하지 않는다. browser abort와 명시 작업 취소를 구분하고 요청 timeout/장기 실행·lease/expiry를 합치지 않는다.
traceparent/tracestate의 검증·상한과 safe current trace·no-store/Vary·원 status 중계는 실제 HTTP/consumer gate다.
새 TTL/skew/size·issuer rotation·운영 deadline이나 Worker 권위는 확정하지 않는다.

## 검사·잔여 gate·다음 범위

Context 정적 검사는 8개 operation·예제 검증 152회·schema 사례 177개·거절 변이 24개다.
공유 예제의 반복 검증을 포함하며 서로 다른 실행/semantic assertion 수가 아니다. NULL의 enum 제약 우회도 거절한다.
정적 결과와 Go의 기존 기술 CI를 새 Workflow 구현·hash/JWT/HTTP/DB/경합/UNKNOWN·Compute child/actual absence 수용으로 해석하지 않는다.
구체 검증·미실행과 전파 상태는 [기록](../../engineering/WORKFLOW_OPENAPI_REVIEW.md)을 따른다.

후속 [consumer 통합 판정](workflow-consumer-review.md)에 실제 source·legacy/원 receipt·불명 pin·Web 중계·parent/child projection을 연결했다.
다음은 identity/full binding·원 admission receipt·불명 source profile 상세화다.
WUC/WT/WFP·WR-DRAFT-01~14·TR-ACC를 재사용하며 새 semantic 계획을 중복 만들거나 통과 처리하지 않는다.
ADR-079/073/AP/LP/삭제 control DRAFT·Member 선형화·private source 물리/수명·Analytics 실제 부재·단일 writer/DB 인계는 계속 열린 조건이다.
일반적인 다음 작업 요청은 Go 업무 구현 전환 승인이 아니다.
