# D10 — 분석 결과 조회

상태: **설계 결정 문서**(2026-12-25). 코드·migration·설정·Main 연결을 바꾸지 않았다. 공개 동작은 Context
[ADR-106](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md)이 채택했고 이 문서는 그것을
Go 안에서 구현하는 방법만 제안한다. 상태 mapping·응답 field·집합·정렬·오류의 **정본은 ADR-106**이며 여기서 다시 정하지 않는다.
[첫 단위 문서의 D10](../analysis-first-unit.md#미결-결정)을 상세화하고 [D14](result-publication-and-ack.md)의 보존 결과를 읽는다.
[상태·Review](../analysis-usecases/status-and-review.md)·[Metric·evidence](../analysis-usecases/metrics-and-evidence.md)·
[조회 저장](../analysis-storage/read-models-and-evidence.md) 후보가 다르게 말한 곳은 ADR-106과 이 문서를 따른다.

후속(2026-12-26): U13은 [격리 구현](../../../engineering/ANALYSIS_RESULT_READ_VERIFICATION.md)했고 U14도 [격리 구현](../../../engineering/ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md)했다.

대조한 source는 Go `e467cf0`, Context `3106d56`이다. 읽었고 실행하지 않았다.

## 범위

| operation | 내부 route | scope(`refinvest:trading-review:analysis:v1`) |
|---|---|---|
| `getOwnerTradingReview` | `GET /internal/trading-review/v1/analysis-runs/{analysisRunId}/review` | `trading-review:analysis:review:read` |
| `getOwnerBehaviorMetric` | `GET .../{analysisRunId}/metrics/{metricId}` | `trading-review:analysis:metric:read` |
| `listOwnerReviewUnits` | `GET .../{analysisRunId}/review-units` | `trading-review:analysis:review-units:list` |
| `getOwnerReviewUnit` | `GET .../{analysisRunId}/review-units/{reviewUnitId}` | `trading-review:analysis:review-unit:read` |

여기에 `COMPLETED` Run의 상태·목록·접수 replay 표현(D10-6)을 더한다. `getReviewUnitEvidence`와 Core 중계는 범위 밖이다.

## D10-1 조립과 모듈 경계

- Analysis: 조회 Use Case와 저장 결과 Reader를 둔다. 지금의 [`runquery`](../../../internal/modules/analysis/runquery/internal/application/query.go)처럼
  owner 조회 → Book 접근 → 차단 Session 확인 순서를 쓴다. 새 package(`resultquery` 후보)면 ADR-0008 목록을 함께 고친다.
- Record: ReviewUnit·capability·품질 값은 Record 소유다. Analysis가 Record table을 읽지 않고 새 공개 contract(Tx-bound)로 읽는다.

| 메서드(후보) | 반환 |
|---|---|
| `Revision(owner, revisionID)` | `capabilitySnapshot`(`capability_json`), `qualitySummary`(`quality_report_json`에 capability를 더한 값, Session 조회와 같은 투영) |
| `ReviewUnits(owner, revisionID, ids)` | 요청한 ID의 발행 ReviewUnit JSON. 최대 100개. 없는 ID는 결과에서 빠짐 |

- owner·parent·삭제 판단과 Run·결과·ReviewUnit 읽기는 **하나의 DB snapshot Tx**에서 한다(`runquery`의 `RequireSnapshot`).
- HTTP는 [`ownerhttp`](../../../internal/modules/analysis/ownerhttp/ownerhttp.go)에 route를 더한다. mount하지 않는다.

## D10-2 공통 판정

| 순서 | 판정 | 구현 |
|---|---|---|
| 1 | Member 권위 | ingress에서 DB 조회 전(ADR-091·092). operation마다 scope 하나, 접수·상태·목록 scope로 대신하지 않음 |
| 2 | 입력 | 단건은 query·body 거절, 목록은 네 query만. 알 수 없는 `metricId`·`membershipRole`, 잘못된 page·size는 `400 REQUEST_INVALID` |
| 3 | owner의 Run 조회 | 없으면 `404`. 타인 소유와 같음 |
| 4 | 상위·Run 삭제/비활성 | `410` |
| 5 | Run 상태 | `PENDING`·`RUNNING` → `409` `retryable: true`, `FAILED` → `409` `false` |
| 6 | 발행 결과 읽기 | `COMPLETED`인데 결과 header나 있어야 할 row가 없으면 `500 INTERNAL_ERROR`. 건너뛰거나 빈 값으로 채우지 않음 |

조회는 `PUBLISHED` 결과만 읽고 Compute를 부르지 않는다. 모든 응답에 `Cache-Control: no-store`다.

## D10-3 Review와 Metric

| 값 | 읽는 곳 |
|---|---|
| Metric 셋·`values`·개수·`requiredCapabilities` | `trading_analysis_result_metrics`(D14-1). `metricId` 오름차순 |
| `memberships.total`, 첫 20개 | `..._memberships`를 `(run_id, metric_id)`로 세고 정렬 key 순 20개 |
| `resultHash`·`evidenceHash` | 결과 header |
| `analysisConfig`·hash·`analyticsVersionSet`·`ledgerRevisionId`·`analysisPeriod` | Run |
| `capabilitySnapshot`·`qualitySummary` | Record contract `Revision` |
| `createdAt` | 결과 `published_at`(= `completedAt`) |
| `findings`·`lineage` | 빈 배열·`null` |

- rational·decimal·microsecond는 저장한 JSON 문자열/안전 정수를 그대로 보낸다. `float64`를 거치지 않는다.
- `evidenceReference`·`comparisonDefinition`·`scalarInputsReference`와 원 `scalarInputs`·`relationIds`·`membershipIds`·`metricHash`는 보내지 않는다.
  색인 투영을 만들 때(D14) 허용 field만 담고 응답 schema test로 확인한다.
- membership 항목의 `exclusionReason`은 `EXCLUDED`에만 있고 그 밖에는 `null`이다.

## D10-4 ReviewUnit 목록·상세

ID 집합은 Analysis가, 사실은 Record가 가진다.

1. 집합: filter 없음 → `..._units`의 `outcomeClassifications` 표시 row. filter 있음 → `..._memberships`에서 `metric_id`·`role` 조건의 `review_unit_id`를 중복 없이.
2. `total`은 그 집합의 ReviewUnit 수, page는 정렬 key 순의 `LIMIT`/`OFFSET`(기본 `0`/`20`, 최대 `100`). 범위 밖은 빈 `items`와 정확한 `total`.
3. 그 page의 ID를 Record `ReviewUnits`로 읽는다. 하나라도 없으면 `500`.
4. 단건은 `..._units`에 있는 ID(분류 또는 membership)만 읽고, 없으면 `404`.

투영은 ADR-106 표를 따른다. `outcome`은 **ReviewUnit의** 값이며 결과의 `outcomeClassifications`로 덮지 않는다. 발행 ReviewUnit에 없는
`grossTradingPnl`·`venuePositionPnl`·`tradingFees`는 field를 생략한다(`0`이 아니다). `reviewUnitId` path는 길이·문자를 제한하고 log에 원값을 남기지 않는다.
(후속: [U14](../../../engineering/ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md#규칙)는 ID의 형식을 따로 정하지 않고 공통 URI 한도와 `404`로 대신했다. 목록이 돌려준 어떤 ID도 단건으로 읽혀야 하기 때문이다.)

## D10-5 응답 크기

`values.pairs`(노출 변화 Metric), Review의 Metric 셋과 quality `validationIssues`는 거래 수에 비례한다. ADR-106은 잘라 보내지 않고 활성화 전에
실측하도록 했다. U13·U14에서 최대 크기 fixture로 응답 byte·heap·시간을 측정해 기록한다. Core 중계 한도를 넘으면 활성화하지 않고 Context에
[C9](#context에서-먼저-정할-것)를 올린다.
(후속: [U13의 측정](../../../engineering/ANALYSIS_RESULT_READ_VERIFICATION.md#arq-a08-응답-크기)에서 노출 변화 Metric이 unit 수의 제곱으로 커졌다. 2,000 unit에서 75 MB다.
[U14의 측정](../../../engineering/ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md#arq-a08-응답-크기)에서 size 100인 ReviewUnit page는 약 110 KB다.)

## D10-6 완료 Run의 상태·목록 표현

지금 [`toResponse`](../../../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/response.go)는 `COMPLETED`를 거절해 `500`이다.
(후속: [U9](../../../engineering/ANALYSIS_COMPLETED_RUN_VERIFICATION.md)가 구현했다. 발행된 결과가 없는 `COMPLETED`만 `500`이다.)
공개 `TradingAnalysisRun`의 완료 형태는 `resultId`·`resultHash`·`evidenceHash`·`completedAt`을 요구한다.

- `runquery`·접수의 Run view가 결과 header를 함께 읽는다. 목록은 page의 Run들을 한 번에 읽는다(N+1 없음).
- 접수 replay도 기존 Run이 완료됐으면 같은 표현이다.
- **발행보다 먼저** 있어야 한다(U9가 U11의 선행).

## Context에서 먼저 정할 것

| ID | 질문 | 정하기 전 |
|---|---|---|
| C9 | 실측한 Metric·Review 응답이 중계 한도를 넘으면 어떻게 하는가(한도 상향, `pairs` page 분리 등). ADR-106은 실측과 자르지 않음만 정했다 | route 비활성. 측정 결과가 한도 안이면 질문이 사라진다. **[U13의 측정](../../../engineering/ANALYSIS_RESULT_READ_VERIFICATION.md#arq-a08-응답-크기)은 기존 중계 한도(2 MiB)를 약 330 unit에서 넘어 결정이 필요하다.** [결정 자료](metric-response-size.md). **결정(2026-12-26): [ADR-107](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md)이 pair를 별도 조회로 나눴고 [격리 구현](../../../engineering/ANALYSIS_PAIR_READ_VERIFICATION.md)했다** |

`lineage`, evidence 조회, membership 첫 page 뒤는 ADR-106이 다음 차수로 정했으므로 묻지 않는다.
(후속 2026-12-27: evidence 조회와 membership 첫 page 뒤는 [C11 결정 자료](review-unit-evidence.md)로 제안했고 [ADR-108](https://github.com/refinvest-dev/context/blob/6b0a1c7659a7ab0805b34089afa4467bc27e6e99/docs/TRADING_REVIEW_UNIT_EVIDENCE_POLICY.md)이 채택했다. [격리 구현](../../../engineering/ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md)했다.)

## Go 내부 질문

| ID | 질문 |
|---|---|
| G12 | Record 공개 contract의 이름과 `analysisaccess`에 합칠지(`analysisreview` 후보로 분리 권장: 접근 판단과 사실 읽기의 소비자·수명이 다르다). **결정(U13): `analysisreview`로 분리** |
| G13 | `quality_report_json`의 `capability` 합성을 Session 조회와 공유할지 Record 안에서 다시 쓸지. **결정(U13): `revisionquality`로 공유** |

## 구현 후속 단위

| 단위 | 범위 | 선행 |
|---|---|---|
| **U9** 완료 Run의 표현 | D10-6. [D14의 순서](result-publication-and-ack.md#구현-후속-단위)에도 있다 | U8 |
| **U13** Review·Metric | 공통 판정, Record `Revision`, 결과 Reader, 두 operation의 Use Case·HTTP·위임 scope(미연결), 크기 측정 | U11 |
| **U14** ReviewUnit 목록·상세 | 집합·정렬·page, Record `ReviewUnits`, 두 operation의 Use Case·HTTP·위임 scope(미연결), 크기 측정 | U13 |

U13·U14가 끝나도 ADR-106의 활성화 조건(Core→Go 실제 수용, 권위·삭제 경합, 원본 결과와 응답의 일치, 응답 크기)은 남는다. Core 중계와 그
수용은 Core·integration의 일이며 이 저장소의 단위가 아니다.

### 수용 기준 초안

`ARQ` = Analysis Result Query.

| ID | 단위 | 조건 |
|---|---|---|
| ARQ-A01 | U13 | 공통 판정의 각 행(403·400·404·410·409 두 종류·500)이 네 operation에서 같고, 권위 거절은 DB를 읽지 않는다 |
| ARQ-A02 | U13 | 다른 operation·접수·상태 scope의 위임과 잘못된 audience를 거절한다. 모든 응답에 `no-store` |
| ARQ-A03 | U13 | 실제 발행한 결과의 Review·Metric이 원본 payload의 값과 field 단위로 같고 공개 schema를 만족한다. 비공개 field가 없다 |
| ARQ-A04 | U13 | 결과의 세 Metric 상태(`AVAILABLE`·표본 부족·capability 부족), 실제 0과 `null`, membership 0·20·21개, 보충 평면 문자가 있는 ID의 순서 |
| ARQ-A05 | U14 | filter 네 조합의 집합·`total`, 기본 목록에 없는 baseline unit의 filter·단건 조회, 결과가 가리키지 않는 unit의 `404` |
| ARQ-A06 | U14 | 정렬·page 경계·범위 밖 page·size 100/101, 저장에 없는 unit의 `500` |
| ARQ-A07 | U13·U14 | 조회와 삭제 접수의 두 commit 순서에서 snapshot이 일관하고, Raw-only 삭제 뒤에는 조회된다 |
| ARQ-A08 | U13·U14 | 최대 크기의 응답 byte·시간·heap 측정 기록. 잘라 보내는 경로가 없다 |
| ARQ-A09 | U13·U14 | `internal/architecture`(Analysis가 Record 공개 contract만 사용), `go vet`, 단위·PostgreSQL test, 문서 링크 |

## 이 문서 밖에 남는 것

evidence 조회·`scalarInputs`·`observations`·`relations` 공개, 재처리 결과의 `lineage`, Book 응답의 pointer([C8](result-publication-and-ack.md#context에서-먼저-정할-것)),
Core 중계·실제 Member 권위·scope 등록(D11), Main mount와 운영 활성화.
