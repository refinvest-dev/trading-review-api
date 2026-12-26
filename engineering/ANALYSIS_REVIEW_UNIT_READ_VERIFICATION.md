# 분석 결과의 ReviewUnit 목록·상세 조회(U14) 격리 구현 검증

[D10의 U14](../docs/design/analysis-worker/result-reads.md#구현-후속-단위)이다(2026-12-26). 발행된 결과가 가리키는 ReviewUnit을 읽는 두 owner
operation을 구현했다. [U13의 두 조회](ANALYSIS_RESULT_READ_VERIFICATION.md)와 합쳐 ADR-106의 네 조회가 모두 격리 구현됐다.

| operation | 내부 route | 위임 scope(`refinvest:trading-review:analysis:v1`) |
|---|---|---|
| `listOwnerReviewUnits` | `GET /internal/trading-review/v1/analysis-runs/{analysisRunId}/review-units` | `trading-review:analysis:review-units:list` |
| `getOwnerReviewUnit` | `GET .../{analysisRunId}/review-units/{reviewUnitId}` | `trading-review:analysis:review-unit:read` |

**운영 활성화가 아니다.** 기본 Main은 분석 HTTP를 조립하지 않는다. 후속으로 더한 [선택 설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)은 기본 꺼짐이다. Core 중계는 없다. 공개 동작의 정본은 Context `3106d56`의
[ADR-106](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md)이다.

## 구현

| 위치 | 내용 |
|---|---|
| [공개 contract](../internal/modules/analysis/contract/resultquery/resultquery.go) | `UnitsQuery`·`UnitQuery`와 결과 값. Record contract의 타입을 노출하지 않는다 |
| [Use Case](../internal/modules/analysis/resultquery/internal/application/unit.go) | U13의 공통 판정(`find`) 뒤에 ID를 고르고 Record에서 사실을 읽는다 |
| [결과 Reader](../internal/modules/analysis/resultquery/internal/adapter/postgres/unit.go) | 집합·`total`·page를 한 문장에서 읽는다 |
| [Record 구현](../internal/modules/tradingrecord/analysisreview/internal/adapter/postgres/unit.go) | 요청한 순서의 발행 ReviewUnit. allocation은 읽지 않는다 |
| [HTTP](../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/unit.go) | 두 route와 응답 |
| [조립](../internal/bootstrap/analysis_http.go) | `NewAnalysisHTTP`가 일곱 operation을 제공한다. Main은 [설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)으로 켤 때 같은 route를 공용 gate 뒤에 둔다 |

새 migration은 없다. `analysis/0012`가 필요하다.

## 규칙

- 판정 순서와 오류는 U13과 같은 code를 쓴다. 결과가 가리키지 않는 unit의 단건 조회는 Revision에 있어도 `404`다.
- 집합은 filter가 없으면 결과가 분류한 unit, 있으면 그 조건의 membership이 가리키는 unit이다. 같은 unit은 한 번만 센다.
- 순서는 저장된 UTF-16 key다. 범위 밖 page는 빈 `items`와 정확한 `total`이다.
- page의 unit이 Revision에 없으면 그 page는 `500`이다. membership이 가리키는데 결과의 unit row가 없으면 그 집합의 모든 page가 `500`이다.
- `outcome`은 ReviewUnit의 값이고 결과의 분류로 덮지 않는다. `grossTradingPnl`·`venuePositionPnl`·`tradingFees`는 field가 없다.
- 공개 schema가 `null`을 허용하는 값이 unit에 없으면 `null`을 보낸다. 저장 JSON에서 field가 빠진 경우와 `null`인 경우를 구분하지 않는다.
- 금액·수량·시각은 저장된 글자 그대로다.
- 빈 filter(`metricId=`), 모르는 값, 반복된 key, 다른 query는 `400`이다.
- unit ID는 Compute가 정한 글자라 형식을 정하지 않는다. 그 path 조각만 percent-encoding을 받는다(다른 ID는 거절한다). 설계의 "길이·문자 제한"은
  모든 owner 요청에 있는 256 byte URI 한도와 "저장할 수 없는 글자는 `404`"로 대신했다. Compute의 ID(`episode_`+64자)는 한도 안이다.

## 수용 기준

[통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_unit_read_test.go)는 운영과 같은 조립을 TLS로 부른다.

| ID | 결과 | 확인한 것 |
|---|---|---|
| ARQ-A01·A02 | 통과 | [U13의 판정 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_read_test.go)가 네 operation에 같은 순서·scope·`no-store`를 확인한다 |
| ARQ-A03 | 통과 | 32가지 집합(filter 없음, Metric 3, role 7, 둘의 조합 21)과 그 안의 모든 unit 단건이, 받은 payload와 Revision에서 만든 기대값과 같다. test용 결과와 실제 Compute 결과(unit 1개, 300개) 모두 |
| ARQ-A05 | 통과 | filter 네 조합, 같은 unit의 두 membership, 목록에 없는 baseline unit의 filter·단건 조회, 결과가 가리키지 않는 unit의 `404` |
| ARQ-A06 | 통과 | page 경계와 범위 밖, size 100·101, 보충 평면 문자가 page 끝에 걸리는 순서, 잃어버린 unit의 `500` |
| ARQ-A07 | 통과 | Session·Book·Account 삭제가 조회의 문장 사이에 끝나도 그 조회는 처음 snapshot 전체를 보인다. Raw-only 삭제 뒤의 응답은 그대로다 |
| ARQ-A08 | 측정함 | [아래](#arq-a08-응답-크기) |
| ARQ-A09 | 통과 | [실행](#실행) |

공개 schema(`ReviewUnitPage`·`ReviewUnit`) 확인은 [U13과 같은 opt-in](ANALYSIS_RESULT_READ_VERIFICATION.md#수용-기준)이고 통과했다. CI에서는 실행되지 않는다.

## ARQ-A08 응답 크기

size 100인 page가 약 110 KB, 단건이 1.1 KB다. page 크기가 상한이라 U13의 Metric처럼 거래 수로 커지지 않는다.

SQL로 만든 결과를 [opt-in test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_read_measure_test.go)로 쟀다. 모든 unit이 capability
13개와 제외 사유 3개를 갖고 membership이 6개씩이다. 각 5회의 중앙값(최대)이며 TLS 권위 확인을 포함하고 응답 전송은 포함하지 않는다.

| unit × allocation | 첫 page | 마지막 page | Metric 하나 | role 하나, 마지막 page | 단건 |
|---|---:|---:|---:|---:|---:|
| 137×100 | 15.3 ms (116.8) | 11.1 ms (12.2) | 9.8 ms (12.5) | 9.5 ms (12.3) | 3.2 ms (3.7) |
| 4,700×2 | 9.0 ms (45.5) | 8.3 ms (9.3) | 20.9 ms (35.2) | 29.1 ms (40.5) | 2.2 ms (2.9) |
| 20,000×1 | 31.9 ms (66.9) | 46.4 ms (48.1) | 63.1 ms (71.1) | 80.2 ms (97.6) | 4.2 ms (5.9) |

- 요청마다 할당은 1.4 MB, heap 증가는 1.2 MB 이하다.
- 모든 page가 집합 전체를 세므로 시간은 unit과 membership 수에 비례한다. membership의 unit·role용 index는 없고, 이 크기에서는 필요하지 않았다.
- 실제 Compute 결과(300 unit)의 size 100인 page는 85 KB, 4.7 ms(5.1 ms)다.
- 제외 사유의 길이와 개수에는 계약상 한도가 없다. 위 값은 고른 모양의 측정이며 이론상 최대가 아니다.

네 조회를 켜는 데 남은 크기 문제는 U13의 노출 변화 Metric([C9](../docs/design/analysis-worker/result-reads.md#context에서-먼저-정할-것))이다.

## 실행

2026-12-26, Windows 11, Go 1.27.4, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55484`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지
않았고 Compute·Context checkout은 읽기만 했다. [U12](ANALYSIS_PIPELINE_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 쓰고, 같은 overlay로
test listener의 주소를 `::1`로 바꿨다.

| 검사 | 결과 |
|---|---|
| `gofmt`, `go vet`(바꾼 module, Linux 대상도), `go build ./...`, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 590개(process 8개 동시) | 통과 573, 실패 3, 건너뜀 14. 실패 3개는 다시 실행해 통과 |
| 나머지 package 70개(위와 동시) | 통과 69, 실패 1(`internal/bootstrap`). 다시 실행해 통과 |
| 실제 Compute test, 크기 측정(환경 변수를 준 별도 실행) | 통과 |

- 처음 실패한 다섯 test(통합 3, bootstrap 2)는 CPU가 100%인 동안의 시간 초과다. 통합 3개는 모두 fixture schema 정리, bootstrap 2개는 `504`와
  `context deadline exceeded`였다. 부하를 줄여 두 번씩 다시 실행했고 모두 통과했다.
- 건너뛴 test는 크기 측정, 실제 Compute 실행, 다른 test가 부르는 보조 process다.
- 실제 Compute 결과는 unit 1개(pipeline test)와 300개(membership 900개, 크기 측정 test) 두 가지로 확인했다.

- 규칙에 결함 19가지를 넣어 test가 잡는지 확인했다. 중복 제거, 분류 여부, 두 filter, unit row 없는 membership, 정렬과 page 계산, 결과가 가리키는지의
  확인, 저장할 수 없는 글자, 잃어버린 unit, 요청 순서, 저장 unit의 ID·금액 확인, 두 scope와 권한 연결, `outcome`·`dataQuality`가 들어 있다. 처음에는
  정렬 결함 하나를 놓쳐 page 끝에 걸리는 경우를 test에 더했다.
- 저장된 unit의 빠진 값(`direction` 등)은 Record와 HTTP가 각각 확인한다. 한쪽을 빼도 통합 test는 통과하므로 두 쪽에 단위 test를 뒀다.
- 미실행: `go test -race`, Linux(CI).

## 하지 않은 것

- evidence 조회, `lineage`, membership의 첫 20개 뒤를 읽는 방법(ADR-106의 다음 차수).
- Main 선택과 설정([후속](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)), Core 중계와 실제 권위의 scope 등록, integration 서비스 E2E.
- 거의 100 MiB인 실제 결과와 동시 조회의 측정.
