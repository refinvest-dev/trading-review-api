# Workflow HTTP/DTO 후보·Go 경계 연결

> **2026-11-16 wire 후속 설계:** [고정 profile·오류·원문 중계 계약](workflow-request-wire-contract.md)이 해당 상세의 현재 기준이다.
> 아래는 고정 source/과거 조사·미결 업무 범위를 포함한다. 신규 Request* schema/registry 설계 확정과 실제 runtime/consumer 수용은 구분한다.

상태: **Context ADR-079/WP01~04 미채택 후보의 Go 연결**. 고정 Context `dbde996080b3b3f607ce4b12637b464573cda895`·[PR](https://github.com/refinvest-dev/context/pull/65)을 참조한다.
[HTTP/registry](https://github.com/refinvest-dev/context/blob/dbde996080b3b3f607ce4b12637b464573cda895/docs/TRADING_REVIEW_WORKFLOW_HTTP_DRAFT.md)·
[DTO](https://github.com/refinvest-dev/context/blob/dbde996080b3b3f607ce4b12637b464573cda895/docs/TRADING_REVIEW_WORKFLOW_DTO_DRAFT.md)·
[WR 수용/전파](https://github.com/refinvest-dev/context/blob/dbde996080b3b3f607ce4b12637b464573cda895/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_ACCEPTANCE_DRAFT.md)가 제품 후보 정본이다.
이번은 문서 모델/예시와 소비 경계 리뷰이며 새 OpenAPI/Go DTO/route·issuer·runtime을 생성하지 않는다.

## 재사용과 새 후보

기존 Account/Book·Import의 삭제 4개와 shared deletion status 1개를 재사용한다. Workflow 내부 WUC-01~04로 조율해도
새 Workflow delete endpoint/경쟁 registry·임의 target body를 만들지 않는다. Import에서 shared status를 읽을 때도 Account/Book 별도 위임이 필요하다.
재처리 4개는 현재 public과 분리된 versioned DTO 후보로 정리했다. public `/trading-review/v2`·internal `/internal/trading-review/v1`의
재처리 path/operation·별도 reprocessing audience/admit/read/cancel scope는 미채택 literal이다.
Go module/application 이름과 HTTP operationId/idempotency namespace를 하나의 문자열로 결합하지 않는다.

## DTO → C/Q/Result 매핑

| 호출 | Go 업무 입력 | 반환/mapper 책임 |
|---|---|---|
| WUC-01 삭제 | 각 기존 path의 typed target·고정 operation/key·검증 actor | durable deletion admission/current View → 기존 202. runtime/purge 완료로 오해하지 않음 |
| WUC-02 상태 | actor/owner·typed request ID | Root 없어도 owner-filtered count/provenance·verified progress View → 200. Query에서 claim/repair 없음 |
| WUC-05 접수 | source/type/target·원 key·outputs/config/publish·optional explicit FAILED parent 후보 | Accepted/Existing 또는 채택 시 RecordedRejection outcome·원 receipt/current Run. HTTP status는 mapper |
| WUC-06/07 | typed Run/Book·validated page/size·현재 actor/Guard | immutable status/page·동일 visibility/items/total·private child 링크 차단 |
| WUC-08 취소 | typed Run·고정 cancel operation/key·actor. body 없음 | 원 cancel decision 또는 먼저 확정된 terminal Run → 202 후보. Compute cancel status 복사 금지 |

public req/res·internal transport DTO·Application Command/Query/Result·Domain/Reader/Store/Compute wire는 다른 모델이다.
입력 owner/operation/scope를 body에서 받아 신뢰하지 않는다. ingress가 registry와 실제 service/서명 위임 검증에서 공급한다.
typed ID·enum/NULL·원 hash/시간/금액을 lossless하게 변환한다. 일반 DTO mapper가 current registry/default를 넣거나 UUID를 새 ID로 바꾸지 않는다.
현재 public API/AnalysisConfig/VersionSet에 없는 field를 Go에서 먼저 구현하지 않는다.

## request validation과 phase-aware 저장

후보 requestedOutputs는 필수 3종 selector다. type별 outputs·완전 AnalysisConfig·지원 target/Compute surface를 함께 검증한다.
LEDGER_ONLY는 config 생략 후보, Analysis 포함은 complete/non-null 후보이며 기존 optional/null request와 consumer 호환성 차이가 있다.
retryOfReprocessingRunId는 새 key+정확 FAILED parent·원 full binding/logical과 연결하는 WP03 후보다. 같은 key의 원 mapping은 바꾸지 않는다.
malformed/foreign/current 접근 거절에는 새 Run/Dispatch가 없다. 원 source tuple을 증명할 수 없는 legacy를 dummy hash로 채워 실패 Run을 만들지 않는다.

WP02 durable rejection은 same Tx의 실패 Run·request/오류 의미 receipt와 함께 commit할 outcome이다.
callback에서 일반 error로 반환해 rollback하지 않으며 진짜 저장/Guard/identity 오류도 삼키지 않는다.
Workflow가 Record/Analysis source capability의 facts를 같은 Tx에서 검증/매핑하고 Record는 Analysis interface/Domain을 import하지 않는다.
commit UNKNOWN은 원 fence/receipt로 조정한 뒤 판정한다. 현재 410/422·원 202의 의미를 새로운 202/422로 바꾸지 않는다.
후보 ErrorResponseV2의 opaque reprocessingRunId는 검증된 recorded failure에서만 mapper가 노출한다. 추측/다른 owner·UNKNOWN에서는 없다.
Application error/result에 HTTP status/header·raw driver/SDK 원인을 넣지 않는다. safe code/message와 원 response-kind·profile·현재 trace를 분리한다.

## authority·수명·공개

Core/Gateway service 인증 AND 서명 사용자 위임·현재 Member authority·Go Account/Book/source 소속/Guard를 모두 확인한다.
audience/scope/act.sub·caller allowlist를 검증하며 기존 Account/Import 토큰을 reprocessing profile로 승격하지 않는다.
삭제 status는 Root ACTIVE 불필요한 owner control이고 정상 Run Query/admission의 data Guard와 다르다.
내부 service/delegation 실패를 Core에서 browser logout/사용자 인증 실패로 무조건 전달하지 않는다.
새 TTL/skew/size/issuer/권한 숫자·Worker/operator profile이나 Member/commit 선형화는 이번 후보로 확정되지 않는다.

request deadline·장기 실행 정책·parent/child lease·Compute/grant/payload/ACK expiry를 구분한다. browser abort/JWT 만료는 접수 취소가 아니다.
worker는 사용자 JWT/request Context를 보존하지 않고 durable pin·현재 권위/claim으로 재개한다. Context는 취소/trace 전파용이며 Tx service lookup이 아니다.
Run response의 outputs·pin·retry lineage는 원 접수/decision에서 읽고 private child/prepare receipt를 공개 결과 링크로 변환하지 않는다.
final requested children·lineage/pair/logical success·모듈 disposition/ACK는 [WFP-P17](workflow-persistence/child-and-publication.md)의 같은 실제 Tx다.
HTTP Publish·worker/remediation·Member delete endpoint를 추가하지 않는다. parent CANCELLED와 Analysis의 4상태를 같은 enum으로 합치지 않는다.

## 수용과 다음 범위

최초 HTTP/DTO 문서 단계는 request/response/relay 의미를 구체화한 범위다. 후속 [OpenAPI 후보](workflow-openapi-review.md)는 정적 shape를 검사하며
실제 decoder·issuer/authority·consumer 호환성은 계속 미검증이다.
WR-DRAFT-01~14·TR-ACC·기존 WUC/WT/WFP 계획을 재사용하고 새로운 semantic 테스트 목록을 중복 생성하지 않는다.
Context/Go 문서 검사는 API schema·JWT·SQL/UNKNOWN·child/Finding/private/actual absence·운영 인계 성공이 아니다.
후속 [OpenAPI 후보 연결](workflow-openapi-review.md)과 [기록](../../engineering/WORKFLOW_OPENAPI_REVIEW.md)에서 exact 분류 선행·
Context public/internal 초안·정적 사례와 Go 경계를 확인한다. 다음은 consumer/legacy·receipt/profile·잔여 gate 통합 리뷰다.
구현 전환·ADR-079/073/AP/LP/삭제 control 채택은 별도다.
