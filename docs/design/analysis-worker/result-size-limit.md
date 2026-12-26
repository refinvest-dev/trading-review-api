# C10 결정 자료 — 분석 결과가 크기 한도를 넘는 문제

후속(2026-12-26): [ADR-107](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md)이 채택했다. Go의 [결과 V2 검증](../../../engineering/ANALYSIS_RESULT_V2_VERIFICATION.md)과 [접수의 거래 수 한도](../../../engineering/ANALYSIS_TRADE_LIMIT_VERIFICATION.md)를 구현했고 Compute의 V2 생산도 끝났다([compute-api#142](https://github.com/refinvest-dev/compute-api/pull/142)·[#143](https://github.com/refinvest-dev/compute-api/pull/143)).

상태: **Context 결정을 위한 제안**(2026-12-26). 코드·계약·설정을 바꾸지 않았다. 결정과 계약의 정본은 Context다.
문제는 [C9 자료](metric-response-size.md#c9로-풀리지-않는-문제-결과-자체의-크기)를 만들다가 찾았다. C9는 조회 응답의 크기, C10은 Compute가 만드는 결과의 크기다.

## 결론

지금은 손실이 잦으면 **거래 약 600~900개**에서 분석이 `RESULT_PAYLOAD_TOO_LARGE`로 실패한다. 재시도해도 같다. 다음 셋을 함께 채택할 것을 제안한다.

1. **손실의 후보를 정의대로 30분 안의 진입으로 줄인다.** 지금 계산 code는 30분이 지난 진입까지 모두 결과에 적는다. 세 Metric의 값은 바뀌지 않는다.
2. **pair마다 반복하는 기준선 ID 목록을 한 번만 적는다.** 잃는 정보가 없다.
3. **분석 기간의 거래 수에 상한을 두고 접수에서 거절한다.** 오래 기다린 뒤 실패하는 대신 기간을 줄이라고 바로 알려 준다.

1과 2를 하면 10분에 한 번 거래하는 모양의 한계가 약 **6,800~9,700개**로 늘어난다(크기로 계산한 값). 그 크기에서는 계산 시간이 다음 문제이므로 상한 값은 구현하고 재서
정한다. 1과 2는 결과의 모양이나 hash를 바꾼다. 아직 활성화한 환경이 없어 지금이 가장 싸다.

## 왜 커지는가

결과 payload에서 거래 수의 제곱으로 커지는 부분은 둘이다.

| 부분 | 내용 | 600개가 모두 손실일 때 |
|---|---|---:|
| 손실의 후보(`relations`) | 손실마다 그 뒤에 연 거래를 전부 한 줄씩 적는다. 다른 상품도 포함한다 | 74.8 MB |
| 기준선 ID 목록(`metrics`의 `pairs`) | pair마다 그 전에 끝난 같은 상품·방향의 거래 ID를 전부 적는다 | 13.4 MB |
| 나머지 전부 | 거래 수에 비례한다 | 8.0 MB |

### 30분이 지난 후보는 정의에 없다

- [계산 정의 §8](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_ANALYTICS.md)은 후보를 "손실 뒤 30분 안에 연 거래"로 정한다. 30분을 넘긴 예제(3번)의 후보는 빈 집합이고, 그 거래는 제외 사유
  `ENTRY_AFTER_WINDOW`로만 나온다. 후보의 역할 목록에도 `AFTER_WINDOW`가 없다.
- 반면 [Compute OpenAPI](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/openapi/compute-api.yaml)의 역할 enum에는 `AFTER_WINDOW`가 있고, [결과 무결성 문서](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md)는 계산 code의 후보를
  그대로 보존하라고 한다. Compute도 이 후보를 빼는 것은 [결과 계약의 변경](https://github.com/refinvest-dev/compute-api/blob/f7f6332cafd5a1c2dd012b1e88b3df17fe459f43/docs/ANALYTICS_RESOURCE_BASELINE.md)으로 본다.

정본끼리 다르게 말하므로 Go나 Compute가 정할 수 없다. Context에서 하나로 맞춰야 한다.

## 선택지별 한계

실제 Compute 계산 code로 쟀다. "한계"는 payload가 100 MiB에 닿는 거래 수다. 거래는 10분에 하나이고 상품·방향은 하나다.

| 안 | 300개 | 큰 경우 | 한계: 손실·이익 번갈아 | 한계: 모두 손실 |
|---|---:|---:|---:|---:|
| 지금 | 13.9 MB | 1,300개 218 MB | 약 890개 | 약 630개 |
| 가. 한도를 512 MiB로 올림 | 13.9 MB | 같음 | 약 2,050개 | 약 1,450개 |
| 나. 후보를 30분으로(제안 1) | 4.9 MB | 2,000개 96 MB | 약 2,100개 | 약 1,500개 |
| 다. ID 목록만 한 번 적음(제안 2) | 12.3 MB | 1,300개 186 MB | 약 960개 | 약 680개 |
| **나+다** | **3.3 MB** | **2,000개 22 MB** | **약 9,700개** | **약 6,800개** |

- 안 가의 한계도 512 MiB로 계산했다. 나머지는 모두 100 MiB다.
- 한계는 잰 크기에서 계산했다. 지금 code로는 900개(번갈아)의 실패와 840개(번갈아)·600개(모두 손실)의 통과 크기를 확인했다.
- 거래가 1시간에 하나면 pair가 없어 안 나만으로 충분하다. 300개가 11.4 MB에서 2.0 MB로 준다.
- **안 나가 듣지 않는 모양이 있다.** 840개를 28분 안에 몰아서 거래하면 모두 30분 안의 후보라 95 MB 그대로다. 그래서 상한(제안 3)이 함께 필요하다.

## 제안 1과 2가 바꾸는 것

### 제안 1: 후보를 30분으로

임시 복사본에서 30분이 지난 후보를 적는 한 줄만 빼고 300개의 결과를 비교했다.

| 확인한 것 | 결과 |
|---|---|
| 세 Metric의 `values`와 개수·상태 | 두 모양(10분·1시간 간격) 모두 같다 |
| 제외 사유 `ENTRY_AFTER_WINDOW`가 붙는 거래(`SELECTION_BOUNDARY`) | 같은 수로 남는다 |
| 후보 역할의 membership(`RELATION_CANDIDATE`) | 1시간 간격에서 299개 → 0개. 10분 간격에서는 같다 |
| Go의 결과 검증 | **code를 고치지 않고 통과한다**(두 모양) |

- 공개 조회에서는 `membershipRole=RELATION_CANDIDATE`인 ReviewUnit 목록과 그 Metric의 `memberships.total`이 줄어든다. 30분이 지난 거래는
  `SELECTION_BOUNDARY`로 계속 읽을 수 있다.
- 사라지는 것은 "어느 손실의 30분 뒤인가"라는 줄이다. 두 거래의 시각에서 다시 구할 수 있다.
- 결과의 field와 고정 vector는 그대로다. vector에는 30분이 지난 후보가 없다. 같은 입력의 `resultHash`는 달라진다.

### 제안 2: ID 목록을 한 번만

상품·방향마다 기준선 거래를 종료 순서로 한 번 적고, pair에는 앞에서 몇 개까지인지만 적는다. pair의 목록이 항상 그 순서의 앞부분임을 무작위 pair 1,452개에서
[확인했다](metric-response-size.md#id-목록을-되찾는-방법).

- 근거를 결과와 hash에서 생략하지 않는다는 [ADR-060](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/DECISIONS.md)을 지킨다. 개수만 남기면 이 규칙에 어긋나므로 결과에서는 목록을 둔다.
- 결과의 field가 바뀌므로 결과 schema·hash 문서·고정 vector와 Compute·Go의 검증을 함께 고쳐야 한다.
- 공개 응답은 별개다. [C9의 제안](metric-response-size.md#결론)(pair를 page로, ID는 개수로)을 그대로 쓸 수 있고, Go가 저장할 양도 준다.

## 고르지 않은 안

| 안 | 이유 |
|---|---|
| 가. 한도만 올림 | 5배의 크기로 거래 수는 2.3배만 는다. 1,300개(218 MB)를 만들 때 Compute가 이미 915 MB를 썼다. Go의 수신도 33 MB 결과에 최대 200 MB를 쓴다([U12](../../../engineering/ANALYSIS_PIPELINE_VERIFICATION.md)) |
| 압축 전송 | 결과 전달 규칙이 압축을 금지하고, 한도는 풀린 크기에 건다. Compute와 Go의 메모리도 그대로다 |
| 넘는 만큼 잘라서 성공 | 모든 정본이 금지한다 |
| 결과를 여러 조각으로 전달 | 양이 줄지 않는다. 전달·재시도·검증 규칙을 모두 새로 만들어야 한다 |
| 상한만 둠(제안 3만) | 지금 크기라면 상한이 500개쯤이어야 한다. 활발한 사용자는 몇 달치도 한 번에 분석하지 못한다 |

## 제안 3: 접수의 상한

- **무엇을 세나:** 분석 기간 안에 열거나 닫은 ReviewUnit의 수. 후보와 pair는 이 거래에서만 나온다. 사용자가 이해하고 고칠 수 있는 값이다.
- **어디서:** Go의 접수. 거래와 시각이 이미 Revision에 저장돼 있어 Run을 만들기 전에 거절할 수 있다.
- **어떻게 알리나:** 새 공개 오류로 `422`를 주고 상한과 실제 수를 알린다. 이름은 Context가 정한다. 기존 `INVALID_ANALYSIS_CONFIG`는 값이 잘못됐다는 뜻이라 맞지 않는다.
- **사용자가 할 일:** 기간을 줄인다. 지금처럼 제곱으로 커질 때는 기간이 절반이면 결과는 약 4분의 1이다.
- **완전한 보장은 아니다.** 여러 상품을 같은 순간에 여는 거래가 많으면 pair가 거래 수보다 훨씬 많아진다. 드문 경우의 `RESULT_PAYLOAD_TOO_LARGE` 실패는 그대로 둔다.

**상한의 값.** 제안 1·2를 구현한 뒤 실제 배포와 같은 환경에서 재서 정한다. 크기보다 시간이 먼저 걸릴 수 있다. 제안 1만 넣은 code가 1,000개에 22초, 2,000개에 127초 걸렸다. pair마다 이전
거래를 모두 다시 살피기 때문이며, 계약을 바꾸지 않고 Compute에서 줄일 여지가 있다.

## Context에서 정할 것

| 항목 | 제안 |
|---|---|
| 후보의 범위 | 30분 안의 진입만. `TRADING_ANALYTICS.md` §8을 정본으로 하고 OpenAPI의 `AFTER_WINDOW`와 결과 무결성 문서를 맞춘다 |
| 기준선 목록의 표현 | 상품·방향별 목록과 pair의 개수 |
| 결과의 버전 | 결과 schema와 hash 규격을 V2로 올린다. 활성화한 환경이 없으므로 V1을 함께 지원하지 않는다 |
| Metric 정의의 버전 | 올리지 않는다. 모집단·식·값이 같다. 계산 code의 `implementationDigest`는 바뀐다 |
| 거래 수 상한 | 접수에서 `422`. 값은 구현 뒤 측정으로 정하고, 접수를 여는 조건에 넣는다 |
| C9와의 순서 | 함께 결정한다. 둘 다 pair의 모양을 바꾸므로 Go·Core·OpenAPI를 한 번만 고친다 |

채택한 뒤의 작업은 Context(문서·OpenAPI·고정 vector), Compute(계산·결과 조립), Go(결과 검증·접수 상한·C9의 pair 저장) 순서다. C10만 보면 Core는 새 오류 code의 중계만 필요하다.

**일부만 고른다면** 제안 1이 먼저다. 가장 작은 변경으로 한계가 두 배 넘게 늘고 Go를 고치지 않아도 된다.

## 측정 방법과 한계

- 2026-12-26, Windows 11에서 Compute `f7f6332`의 입력 검증·계산·결과 조립·hash·직렬화를 저장소 밖 script로 불렀다. DB·HTTP·Worker는 거치지 않았다.
- 입력은 Compute의 합성 도구를 고쳐 만들었다. 거래마다 체결 2개, 근거 row 2개다. 체결이나 근거가 더 많으면 같은 거래 수에서 더 크다.
- 안 다와 나+다는 만든 결과에서 ID 목록의 크기를 뺀 계산이다. 새 표현이 더하는 약 75 byte/거래는 한계 계산에 넣었다. 구현하지 않았다.
- 안 가의 218 MB는 한도를 512 MiB로 주고 직렬화까지 했다. 그 크기의 전달과 Go 수신은 시험하지 않았다.
- 시간은 다른 측정 두세 개와 함께 돌 때 한 번씩 쟀다. 증가하는 모양만 보고 운영 시간으로 쓰지 않는다.
- Go의 검증은 실제 검증 함수에 두 결과를 넣어 확인했다. 저장·발행·삭제까지는 돌리지 않았다.
- 실제 사용자의 거래 수와 손실 비율은 모른다.

대조한 source는 Go `d711146`, Context `3106d56`, Compute `f7f6332`다.
