# C9 결정 자료 — 노출 변화 Metric의 응답 크기

후속(2026-12-26): [ADR-107](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md)이 안 4를 채택했다. [공개 `values`에서 pair를 빼는 것](../../../engineering/ANALYSIS_RESULT_V2_VERIFICATION.md)과 [pair 저장·조회](../../../engineering/ANALYSIS_PAIR_READ_VERIFICATION.md)를 격리 구현했다.

상태: **Context 결정을 위한 제안**(2026-12-26). 코드·계약·설정을 바꾸지 않았다. 결정과 공개 계약의 정본은 Context다.
질문은 [D10의 C9](result-reads.md#context에서-먼저-정할-것), 처음 잰 값은 [U13의 측정](../../../engineering/ANALYSIS_RESULT_READ_VERIFICATION.md#arq-a08-응답-크기)이다.

## 결론

**`pairs`를 Review·Metric 응답에서 빼고 page로 읽는 조회를 하나 더한다. pair의 `baselineEpisodeIds`는 개수로 바꾼다.** (아래의 안 4)

- 아래 모양들에서 Review와 Metric은 각각 약 24 KB 이하로 계산되고, pair page는 size 100에서 약 70 KB다. 거래 수가 늘어도 기존 중계 한도 2 MiB를 유지할 수 있다.
- pair마다의 비율·차이·기준선 값은 모두 남는다. 빠지는 것은 기준선 거래의 ID 목록뿐이고, 그 목록은 공개된 다른 값으로 되찾을 수 있다.
- 공개 schema가 바뀌지만 아직 이 조회를 쓰는 곳이 없어 지금이 가장 싸다. 대신 조회가 넷에서 다섯으로 늘고 Go·Core의 작업이 하나씩 늘어난다.

조회를 더 빨리 여는 것이 중요하면 안 3(ID 목록만 개수로 바꿈)이 차선이다. 지금 만들 수 있는 보통의 결과는 0.5 MB 아래지만, pair가 약 3,000개를
넘으면 다시 2 MiB를 넘는다.

**함께 알아야 할 것:** 손실이 잦은 분석은 조회 전에 먼저 실패한다. 거래 600~900개쯤에서 Compute의 결과가 100 MiB를 넘는다. C9로는 풀리지 않아
[따로 정해야 한다](#c9로-풀리지-않는-문제-결과-자체의-크기).

## 왜 커지는가

손실 뒤 30분 안의 다음 진입마다 pair가 하나 생긴다. pair는 "손실이 끝나기 전에 종료된 같은 상품·방향의 거래" 전부의 ID를
`baselineEpisodeIds`에 싣는다. ID 하나가 75 byte이고 뒤의 pair일수록 목록이 길어 전체는 거래 수의 제곱으로 커진다.

Review는 Metric 셋을 그대로 담으므로 같은 양을 한 번 더 보낸다. 다른 두 Metric은 거래 수와 거의 무관하다.

## 선택지별 크기

실제 Compute 계산 code로 만든 `values`의 byte다. 응답에는 여기에 다른 field 약 2 KB가 붙는다. MB는 10^6 byte다.

| 거래의 모양(상품·방향 하나) | pair | 안 1: 지금 그대로 | 안 2: gzip | 안 3: ID를 개수로 | 안 4: pair를 뺀 `values` | 안 4: pair 100개 page | 안 5: ID 목록 공유 |
|---|---:|---:|---:|---:|---:|---:|---:|
| 300개, 모두 손실 | 299 | 3.6 MB | 0.30 MB | 0.21 MB | 6.2 KB | 68 KB | 0.23 MB |
| 600개, 모두 손실 | 599 | 13.8 MB | 4.1 MB | 0.42 MB | 10.0 KB | 69 KB | 0.46 MB |
| 300개, 손실·이익 번갈아 | 150 | 1.8 MB | 0.16 MB | 0.11 MB | 4.3 KB | 68 KB | 0.13 MB |
| 840개, 손실·이익 번갈아 | 420 | 13.5 MB | 5.6 MB | 0.30 MB | 8.1 KB | 69 KB | 0.36 MB |
| 2,200개, 이익 2,000개 뒤 손실 200개 | 199 | 31.5 MB | 16.0 MB | 0.14 MB | 4.9 KB | 68 KB | 0.31 MB |

- 지금 그대로면 **모두 손실인 거래 약 230개**에서 2 MiB를 넘는다(크기로 계산한 값). U13의 "약 330개"는 손실과 진입이 번갈아 나오는 모양의 값이다.
- pair 하나는 ID를 빼면 700 byte 아래다.
- pair 수는 거래 수보다 많을 수 있다. 손실 20개 뒤 같은 순간에 8건을 진입하면 pair가 160개다. 그래서 page가 없는 안은 거래 수만으로 상한을 말할 수 없다.

## 선택지 비교

| 안 | 공개 계약의 변화 | 잃는 것 | 크기의 상한 | 작업 |
|---|---|---|---|---|
| 1. 중계 한도 상향 | 없음(한도 값만) | 없음 | 없음. 잰 것만 31.5 MB라 16 MiB로도 부족하다 | Core: 큰 응답의 중계·검증. Go: 동시 요청 제한(19 MB 응답에 heap 173~246 MB) |
| 2. 압축 | `Content-Encoding` 허용 | 없음 | 없음. 목록이 gzip의 32 KB window보다 길어지면 절반가량만 준다 | Core는 지금 압축된 응답을 거절한다. 푼 뒤의 크기와 메모리는 안 1과 같다 |
| 3. ID를 개수로 | `baselineEpisodeIds` → `baselineEpisodeCount` | pair별 ID 목록(되찾을 수 있음) | pair 수에 비례. 약 3,000개에서 2 MiB | Go: 투영 변경. Core: 응답 검증 |
| **4. pair를 page로** | 안 3에 더해 `values.pairs` 제거, 조회 하나와 scope 하나 추가 | 안 3과 같음 | **page 크기로 정해진다** | Go: pair 저장 table·조회. Core: 중계 하나 더. Authority: scope 하나 |
| 5. ID 목록 공유 | 상품·방향마다 ID 목록 하나, pair에는 앞에서 몇 개인지 | 없음 | 거래 수와 pair 수에 비례 | 안 3과 비슷. 읽는 쪽이 목록을 잘라 써야 한다 |
| 6. 1차에서 pair를 뺌 | `values.pairs` 제거 | pair별 비율·차이를 볼 방법 | 안 4와 같음 | 가장 적다 |

**고르지 않은 이유**

- **안 1·2**는 크기 문제를 뒤로 미룬다. 한 화면을 위해 같은 ID 목록을 수십 MB 보내고, Core와 사용자 기기도 그만큼 받아야 한다.
- **안 5**는 정확하지만 읽기 어렵고 여전히 상한이 없다. ID 목록이 필요한 화면이 아직 없다.
- **안 6**은 [계산 정의](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_ANALYTICS.md)가 요구하는 pair별 비율·차이를 볼 수 없게 한다. ADR-106이 단일 값을 버린 이유와도 어긋난다.
- **`pairs`만 page로 나누고 ID 목록을 두는 방법**도 봤다. pair 100개 page가 1.6~16.2 MB라 해결되지 않는다.

### ID 목록을 되찾는 방법

이미 있는 `listReviewUnits`에 `metricId=INITIAL_EXPOSURE_CHANGE_AFTER_LOSS&membershipRole=PRIOR_BASELINE`을 주면 기준선 거래 전부가 나온다. 그 안에서
다음을 모두 만족하는 거래가 그 pair의 목록이다.

- pair의 진입 거래와 상품·방향이 같다.
- `closedAt`이 그 pair의 손실 거래의 `closedAt`보다 빠르다.

상품 셋, 두 방향, 같은 시각의 종료, 누락된 값이 섞인 무작위 거래 묶음 400개를 실제 계산 code에 넣어 pair 1,452개(목록이 있는 것 1,043개)에서 모두
일치했다. Analytics V1의 규칙에서만 성립한다. 원래 목록은 보존한 원본 결과에 그대로 남으므로 근거 조회(다음 차수)에서 정확한 값을 공개할 수도 있다.

## Context에서 정할 것

안 4를 고르면 다음을 함께 정한다. 오른쪽은 제안이다.

| 항목 | 제안 |
|---|---|
| 공개 operation | `listExposureChangePairs`, `GET /trading-analysis-runs/{analysisRunId}/metrics/{metricId}/pairs` |
| 위임 scope | `trading-review:analysis:metric-pairs:list` |
| 다른 `metricId` | `400 REQUEST_INVALID`. 다른 두 Metric에는 pair가 없다 |
| 순서와 page | 결과에 저장된 순서(`lossId`, `entryId`, `currency`), ADR-093의 page 규칙(기본 20, 최대 100) |
| `total` | `values.pairCount`와 같다. 다르면 `500` |
| 판정·오류·삭제 | ADR-106의 다른 조회와 같다 |
| 중계 한도 | 다섯 조회 모두 2 MiB. 넘으면 자르지 않고 실패한다 |
| 활성화 조건 | ADR-106의 "네 조회"를 다섯으로 바꾼다 |

고칠 Context 문서는 ADR-106과 정책 문서, 공개·내부 OpenAPI(`ExposureChangeMetricValues`, `ExposureChangePair`), Member Authority의 scope다. Compute의 결과
wire·hash와 계산 정의는 바뀌지 않는다. 원본 결과를 그대로 보존하고 응답에서만 다르게 보이기 때문이다.

Go에서는 발행 때 pair를 따로 저장해야 한다. 지금은 투영 전체를 글자 하나로 저장해, 읽을 때 자르면 매번 수십 MB를 읽는다. 새 migration이 필요하다.

## C9로 풀리지 않는 문제: 결과 자체의 크기

Compute는 손실마다 그 뒤의 **모든** 진입을 후보로 결과에 남긴다. 30분이 지난 진입과 다른 상품도 포함한다. 그래서 응답과 별개로 결과 payload가 손실 수와
거래 수의 곱으로 커진다. 거래 600개가 모두 손실일 때 이 후보(`RELATIONS`)가 payload의 78%다.

| 거래의 모양 | 결과 payload | 100 MiB(104.9 MB) 한도 |
|---|---:|---|
| 600개, 모두 손실 | 96 MB | 통과 |
| 640개, 모두 손실, 1시간 간격(pair 없음) | 89 MB | 통과(`COMPLETED`) |
| 840개, 손실·이익 번갈아 | 95 MB | 통과 |
| 900개, 손실·이익 번갈아 | 한도 초과 | **`RESULT_PAYLOAD_TOO_LARGE`로 실패** |

- 손실이 거의 없는 4,700개는 32.7 MB로 통과했다([U13](../../../engineering/ANALYSIS_RESULT_READ_VERIFICATION.md#거래가-많은-실제-compute-결과)). 앞선 크기 측정이 이 문제를 드러내지
  못한 이유다.
- 한도를 Compute의 기본 최대인 512 MiB로 올려도 거래 수로는 약 2.2배다(제곱이므로). 결과 크기는 5배가 되고 저장·전송·메모리도 그만큼 는다.
- Compute 문서는 후보 수가 제곱으로 늘고, 후보를 빼는 것은 [결과 계약의 변경](https://github.com/refinvest-dev/compute-api/blob/f7f6332cafd5a1c2dd012b1e88b3df17fe459f43/docs/ANALYTICS_RESOURCE_BASELINE.md)이라고 이미 적었다.
- 이 실패는 재시도로 풀리지 않는다. 접수를 열기 전에 지원할 거래 수를 정하고, 넘을 때 미리 거절할지 결과 계약을 줄일지 골라야 한다.

이것을 새 질문 **C10**으로 올릴 것을 제안한다([결정 자료](result-size-limit.md)). C9의 답을 바꾸지는 않는다. 다만 C10으로 더 큰 분석이 가능해지면 안 3은 상한을 넘게 되고 안 4는 그대로다.

## 측정 방법과 한계

- 2026-12-26, Windows 11에서 Compute `f7f6332`의 실제 입력 검증·계산·결과 조립 code를 저장소 밖 script로 불렀다. DB·HTTP·Worker는 거치지 않았다.
  입력은 Compute의 합성 도구를 고쳐 만들었다(64자리 ID, 매번 다른 가격·수량). 가격과 손익은 서로 맞춘 값이 아니며 크기에는 영향이 작다.
- 안 1의 값은 U13이 SQL로 만든 결과와 맞는다(300개: 둘 다 1.8 MB).
- 한도 표의 640개와 900개는 100 MiB 한도를 준 직렬화까지 실행했다. 600개와 840개는 항목 크기의 합이다.
- 안 3~5는 크기만 계산했다. Go와 Core에 구현하지 않아 시간과 메모리는 재지 않았다.
- 실제 사용자 거래의 손실 비율과 거래 수는 모른다. 위 모양은 크기를 보기 위해 고른 것이다.
- Review의 `qualitySummary`도 품질 issue 수에 따라 커지지만 재지 않았다. 안 4로도 이 부분의 상한은 생기지 않는다.

대조한 source는 Go `d57bd96`, Context `3106d56`, Compute `f7f6332`, Core `084a376`이다.
