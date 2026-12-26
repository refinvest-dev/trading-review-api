# 분석 결과의 Review·Metric 조회(U13) 격리 구현 검증

[D10의 U13](../docs/design/analysis-worker/result-reads.md#구현-후속-단위)이다(2026-12-26). 발행된 결과를 읽는 두 owner operation을 구현했다.

| operation | 내부 route | 위임 scope(`refinvest:trading-review:analysis:v1`) |
|---|---|---|
| `getOwnerTradingReview` | `GET /internal/trading-review/v1/analysis-runs/{analysisRunId}/review` | `trading-review:analysis:review:read` |
| `getOwnerBehaviorMetric` | `GET .../{analysisRunId}/metrics/{metricId}` | `trading-review:analysis:metric:read` |

**운영 활성화가 아니다.** 기본 Main은 분석 HTTP를 조립하지 않는다. 후속으로 더한 [선택 설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)은 기본 꺼짐이다. Core 중계는 없다. ReviewUnit 목록·상세(U14)는 포함하지
않는다([따로 구현](ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md)했다). 공개 동작의 정본은 Context `3106d56`의
[ADR-106](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md)이다.

**[큰 응답](#arq-a08-응답-크기)은 활성화 전에 Context의 결정(C9)이 필요하다.** 같은 상품·방향의 unit이 330개쯤이면 응답이 2 MiB를 넘는다.
(후속: ADR-107이 결정했다. [결과 V2](ANALYSIS_RESULT_V2_VERIFICATION.md)부터 `pairs`를 이 응답에 싣지 않는다. 아래 pair 측정은 V1의 기록이다.
pair는 [목록 조회](ANALYSIS_PAIR_READ_VERIFICATION.md)로 읽는다.)

## 구현

| 위치 | 내용 |
|---|---|
| [공개 contract](../internal/modules/analysis/contract/resultquery/resultquery.go) | 두 query, 결과 값, 오류 |
| [Use Case](../internal/modules/analysis/resultquery/internal/application/query.go) | 두 operation이 함께 쓰는 판정(`find`)과 조립 |
| [Metric 해석](../internal/modules/analysis/resultquery/internal/application/metric.go) | 저장된 투영을 정확한 공개 property로만 읽는다 |
| [결과 Reader](../internal/modules/analysis/resultquery/internal/adapter/postgres/reader.go) | 결과 header, Metric, membership의 수와 첫 20개 |
| [Record contract](../internal/modules/tradingrecord/contract/analysisreview/analysisreview.go)·[구현](../internal/modules/tradingrecord/analysisreview/internal/adapter/postgres/reader.go) | 분석한 Revision의 capability와 품질 요약(G12: `analysisaccess`와 분리) |
| [품질 투영](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/revisionquality/quality.go) | ImportSession 조회와 함께 쓴다(G13). Session 조회의 1 MiB 한도는 그대로다 |
| [HTTP](../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/result.go) | 두 route와 응답. 저장에 없는 상태는 보내지 않고 `500` |
| [조립](../internal/bootstrap/analysis_http.go) | `NewAnalysisHTTP`가 다섯 operation을 제공한다. Main은 [설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)으로 켤 때 같은 route를 공용 gate 뒤에 둔다 |

새 migration은 없다. `analysis/0012`가 필요하다.

## 규칙

- 판정 순서는 `403`(권위, DB 전) → `400` → `404` → `410` → `409` → `500`이다. 모르는 `metricId`는 Run이 없어도 `400`이다.
- `PENDING`·`RUNNING`은 `409 RESULT_NOT_AVAILABLE`에 `retryable: true`, `FAILED`는 `false`다. 저장만 되고 발행되지 않은 결과도 `409`다.
- `COMPLETED`인데 발행된 결과나 필요한 값이 없거나 틀리면 `500`이다. 빠진 값을 채우거나 그 Metric만 빼고 보내지 않는다.
- Run·접근·결과·Revision을 한 `REPEATABLE READ` snapshot에서 읽는다. 다른 격리 수준이면 아무것도 읽지 않고 거절한다.
- Metric 조회는 capability만 읽는다. 품질 요약은 Review에만 필요하다.
- `values`는 저장된 JSON 그대로다. 숫자를 다시 해석하지 않는다. membership은 저장된 UTF-16 key의 순서다.
- `createdAt`은 Run의 완료 시각이다. 발행 Tx가 결과의 발행 시각과 같은 값으로 쓴다.
- `findings`는 빈 배열, `lineage`는 `null`이다(ADR-106).

## 수용 기준

[통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_read_test.go)는 운영과 같은 조립을 TLS로 부른다.

| ID | 결과 | 확인한 것 |
|---|---|---|
| ARQ-A01 | 통과 | 두 operation(Metric은 셋 모두)에서 각 행이 같다. 권위 거절은 Run table을 없앤 상태에서도 `403`이다. 결과가 온전하지 않은 11가지는 그 값을 쓰는 조회만 `500`이다 |
| ARQ-A02 | 통과 | 접수·상태·목록·서로의 scope·U14의 scope와 다른 audience는 권위를 부르기 전에 `401`이다. 모든 응답에 `no-store` |
| ARQ-A03 | 통과 | 받은 payload에서 만든 기대값과 응답이 field 단위로 같고 다른 field가 없다. test용 Compute의 결과와 실제 Compute의 결과 모두 |
| ARQ-A04 | 통과 | 세 Metric 상태, 0과 `null`, `2^53+1`과 30자리 수, membership 0·20·21개, 보충 평면 문자의 순서 |
| ARQ-A07 | 통과 | 조회 문장 사이에 Session·Book·Account 삭제가 끝나도 그 조회는 처음 snapshot 전체를 보이고 다음 조회는 `404`나 `410`이다. Raw-only 삭제 뒤의 응답은 그대로다 |
| ARQ-A08 | 측정함 | [응답 크기](#arq-a08-응답-크기) |
| ARQ-A09 | 통과 | [실행](#실행) |

A01·A02·A07·A08·A09는 이 단위의 두 operation 몫이다. U14의 두 operation은 [따로 확인](ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md#수용-기준)했다.

공개 schema 확인은 Context `core-api.yaml`의 `TradingReview`·`BehaviorMetric`을 `jsonschema`로 검사하는 opt-in이다
(`TRADING_REVIEW_TEST_CONTEXT_CORE_API`, python에 `jsonschema`·`PyYAML` 필요). A03·A04의 성공 응답과 실제 Compute 결과가 통과했다. CI에서는 실행되지 않는다.

## ARQ-A08 응답 크기

잘라 보내는 경로는 없다. handler를 process 안에서 부르고 응답을 버리는 writer로 쟀다(각 5회). 시간에는 TLS 권위 확인과 모든 query가 들고
응답 전송은 들지 않는다. heap은 요청 전보다 늘어난 test process의 최고값이고, 할당은 요청 하나의 누적량이다. MB는 10^6 byte다.

### 거래가 많은 실제 Compute 결과

| unit × allocation | 결과 payload | Review | 가장 큰 Metric | Review 시간 중앙값(최대) | 할당 |
|---|---:|---:|---:|---:|---:|
| 300×4 | 2.9 MB | 14.5 KB | 4.1 KB | 4.7 ms (30.9 ms) | 0.3 MB |
| 2800×4 | 27.2 MB | 14.5 KB | 4.1 KB | 7.5 ms (13.0 ms) | 0.3 MB |
| 4700×2 | 32.7 MB | 14.5 KB | 4.1 KB | 5.8 ms (7.1 ms) | 0.3 MB |
| 137×100 | 19.6 MB | 14.5 KB | 4.1 KB | 3.7 ms (4.5 ms) | 0.3 MB |
| 1×9844 | 13.6 MB | 6.4 KB | 1.3 KB | 5.3 ms (5.7 ms) | 0.2 MB |

membership 14,100개도 조회 시간을 늘리지 않았다. 다섯 결과 모두 응답이 payload에서 만든 기대값과 같다.

이 Revision에는 손실 뒤 진입 pair가 거의 없어 **Metric의 최대 크기를 보여 주지 않는다.** 그래서 아래를 따로 쟀다.

### pair가 많은 노출 변화 Metric

`INITIAL_EXPOSURE_CHANGE_AFTER_LOSS`의 pair마다 `baselineEpisodeIds`가 그 전에 끝난 같은 상품·방향의 모든 unit을 싣는다(Compute
`engine.py`). 개수 한도가 없어 **응답이 unit 수의 제곱으로 커진다.** unit의 절반이 손실, 절반이 다음 진입인 Metric을 SQL로 만들어 쟀다.

| 같은 상품·방향의 unit | pair | 응답 | 시간 중앙값(최대) | heap 최고 | 할당 |
|---:|---:|---:|---:|---:|---:|
| 300 | 150 | 1.8 MB | 34~48 ms (50 ms) | 14~17 MB | 24 MB |
| 500 | 250 | 4.8 MB | 257~273 ms (308 ms) | 44~56 MB | 71 MB |
| 1,000 | 500 | 19.0 MB | 260~266 ms (342 ms) | 173~246 MB | 280 MB |
| 2,000 | 1,000 | 75.5 MB | 1.05~1.07초 (1.23초) | 664~751 MB | 1.04 GB |

- 범위는 Review와 그 Metric 조회의 값이다. 둘은 같은 `values`를 싣는다. 다른 두 Metric의 응답은 이 test에서 2.9 KB 이하다.
- 위 한도는 Compute의 payload 한도(100 MiB)뿐이다. 이 모양이면 2,350 unit 근처에서 닿는다(byte로 계산한 값이며 실행하지 않았다).
  (후속 정정: 이 계산은 Metric만 셌다. 실제 payload에는 손실마다의 진입 후보가 있어 900 unit에서 이미 [한도를 넘는다](../docs/design/analysis-worker/metric-response-size.md#c9로-풀리지-않는-문제-결과-자체의-크기).)
- 다른 작업이 도는 중에 쟀다. 500 unit이 1,000 unit만큼 걸린 이유는 밝히지 않았다. byte와 할당은 반복마다 같거나 거의 같다.
- 분석 결과의 Core 중계는 아직 없어 한도도 없다. Core의 기존 owner 조회 중계는 단건 응답을 2 MiB로 제한한다
  (`ImportSessionProjectionValidator`, Account·Book 목록). 같은 한도라면 약 330 unit부터 중계하지 못한다.

**판단.** Go에서 자르거나 한도를 두지 않는다. [C9](../docs/design/analysis-worker/result-reads.md#context에서-먼저-정할-것)는 이제 실제 질문이다([결정 자료](../docs/design/analysis-worker/metric-response-size.md)).
중계 한도와 `pairs`·`baselineEpisodeIds`를 싣는 방법을 Context에서 정하기 전에는 route를 켤 수 없다. 켤 때는 동시 요청 수의 상한도 필요하다.

## 실행

2026-12-26, Windows 11, Go 1.27.4, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55483`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지
않았고 Compute·Context checkout은 읽기만 했다. [U12](ANALYSIS_PIPELINE_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 썼다.

| 검사 | 결과 |
|---|---|
| `gofmt`, `go vet ./...`(Linux 대상도), `go build ./...`, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 587개(test마다 process 하나, 동시 4개) | 통과 575, 실패 0, 건너뜀 12 |
| 나머지 package 69개 | 통과 |
| 실제 Compute test, 크기 측정(환경 변수를 준 별도 실행) | 통과. 아래의 Book 삭제 단계는 제외 |

- 건너뛴 12개는 크기 측정, 실제 Compute 실행, 다른 test가 부르는 보조 process다.
- 실제 Compute test는 이 PC의 WinError 10014로 Compute API가 listen하지 못해 한 번 시간 초과로 실패했고, 다시 실행해 통과했다.

- 규칙에 결함 15가지를 넣어 모두 test가 잡는지 확인했다. `retryable` 구분, 차단된 Session, 결과 header·Metric 수·빠진 property의 확인, 두 membership
  조건(정렬 key·Metric 구분), 소유자, 격리 수준, 위임 scope, 품질 확인과 capability 합성, hash 바꿈, 숫자의 float 변환, 빈 `?`가 들어 있다.
- property 개수를 따로 세던 확인 하나는 넣은 결함을 다른 확인이 이미 막아 지웠다.
- 기존 test의 바뀐 점: 발행 fixture의 capability를 공개 enum에 있는 값(`CLOSED_OUTCOME`)으로 바꿨다. 상위 삭제의 `410` test가 두 조회도 확인한다.
- 미실행: `go test -race`, Linux(CI).

## 측정 중에 찾은 기존 문제: 큰 Book의 삭제가 끝나지 않음

크기 측정의 마지막 단계인 Book 삭제가 2800×4(기록 36,400개, allocation 11,200개)에서 11분 동안 끝나지 않아 멈췄다. 삭제 Worker는 매번 20초의
기본 `TICK_TIMEOUT`에 원장 정리 Tx가 취소되고 처음부터 다시 했다(10회 이상). DB log의 취소 지점은 `trading_ledger_revision_records` 삭제가
`trading_ledger_allocations`를 확인하는 FK 검사와 그 뒤의 `trading_records` 삭제였다.

- `trading_ledger_allocations`에는 `(revision_id, record_id)` index가 없다. fixture뿐 아니라 Core migration에도 없다. 그래서 기록 하나를
  지울 때마다 그 Revision의 allocation을 훑는다. Core V23의 index는 있는 상태였다.
- U12에서는 같은 모양이 끝났으므로 20초 안팎의 경계에 있다. 이번에는 다른 test가 함께 돌고 있었지만, 그것이 끝난 뒤에도 반복됐다.
- 이 단위가 바꾼 code가 아니다. 필요한 index와 전후 시간은 [따로 쟀다](LEDGER_DELETION_SIZE_VERIFICATION.md). 나머지 세 모양은 저장소 밖 overlay로
  삭제 단계를 빼고 쟀다.

## 하지 않은 것

- ReviewUnit 목록·상세([U14](ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md)가 더했다), evidence 조회, `lineage`.
- Main 선택과 설정([후속](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)), Core 중계와 실제 권위의 scope 등록, integration 서비스 E2E.
- 거의 100 MiB인 결과와 동시 조회의 측정. 품질 issue가 많은 Revision의 응답 측정.
