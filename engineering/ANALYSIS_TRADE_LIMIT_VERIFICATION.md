# 접수의 거래 수 한도 격리 구현 검증

Context [ADR-107의 거래 수 한도](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md)를 Go 접수에 구현하고 값을 정할 근거를 쟀다(2026-12-26).
분석 기간의 거래가 한도보다 많으면 Run을 만들지 않고 기간을 줄이라고 바로 알린다. ADR-107의 Go 몫은 이것으로 끝난다.

**운영 활성화가 아니다.** 기본 Main은 접수를 조립하지 않는다(후속: [API Main의 선택 설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)이 생겼고 기본은 꺼짐이다). 새 migration은 없다. Compute와 Core는 고치지 않았다.

**활성화 전에 Compute에서 고쳐야 할 것을 찾았다.** 손실 뒤 재진입이 많으면 결과 크기와 상관없이 [분석이 실패한다](#compute의-자릿수-제한).
(후속 2026-12-26: Compute `main` `61d7dd5`가 고쳤다. [compute-api#142](https://github.com/refinvest-dev/compute-api/pull/142)·[#143](https://github.com/refinvest-dev/compute-api/pull/143). 아래 측정과 재현은 고치기 전 기록이다.)

## 규칙

| 항목 | 내용 |
|---|---|
| 세는 것 | 그 Revision의 ReviewUnit 가운데 `openedAt` 또는 `closedAt`이 분석 기간 안인 것. 둘 다 안이어도 한 번 센다. 기간의 시작은 포함하고 끝은 포함하지 않는다. 아직 닫지 않은 거래는 `openedAt`만 본다 |
| 시점 | 접수 Tx 안에서 key와 기존 Run을 확인한 뒤, 새 Run을 만들기 직전. V2 보충 입력 확인 다음이다 |
| 적용하지 않는 것 | 같은 key의 재호출과 기존 Run에 합류하는 새 key. 한도를 낮춘 뒤에도 원래 Run을 돌려준다 |
| 새 Run으로 보는 것 | 실패한 분석을 새 key로 다시 요청할 때도 센다 |
| 거절 | `422 ANALYSIS_TRADE_COUNT_EXCEEDED`, `retryable: false`. 한도와 같으면 받는다. Run·Dispatch·key를 남기지 않아 같은 key로 기간을 줄여 다시 요청할 수 있다 |
| message | `분석 기간의 거래가 9000건으로 한도 5000건을 넘습니다. 기간을 줄여 다시 요청하세요.` |

한도는 `TRADING_REVIEW_ANALYSIS_MAX_TRADES`다. 양의 정수만 받고 **기본값이 없다.** 없거나 잘못되면 접수를 조립하지 않는다.

| 위치 | 내용 |
|---|---|
| [`CountTrades`](../internal/modules/tradingrecord/contract/analysisadmission/source.go)·[SQL](../internal/modules/tradingrecord/analysisadmission/internal/adapter/postgres/trades.go) | Record가 같은 Tx에서 센다. Analysis는 Record의 table을 읽지 않는다 |
| [`Admit`](../internal/modules/analysis/admission/internal/application/admit.go) | 한도와 비교하고 `TooManyTrades`(거래 수, 한도)를 돌려준다 |
| [HTTP 오류](../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/error.go) | `422`와 두 숫자를 넣은 message |
| [설정](../internal/platform/config/analysis.go)·[조립](../internal/bootstrap/analysis_admission.go) | 필수 설정과 연결 |

거래 20,000건(건당 약 3 KB)인 Revision을 세는 데 약 0.4초 걸렸다(다른 측정과 함께 실행). 그동안 같은 Account의 다른 접수는 기다린다.

## 권장 값

**2,000건을 권장한다.** [자릿수 제한](#compute의-자릿수-제한)을 고친 Compute(`61d7dd5` 이후)를 함께 배포할 때의 값이다. 그 전 Compute로 접수를 연다면 700건 이하여야 한다.
(정정 2026-12-27: 접수를 여는 Compute는 재진입 거래를 빠뜨리는 결함을 고친 `eb34100`([compute-api#144](https://github.com/refinvest-dev/compute-api/pull/144)) 이후여야 한다. 한도는 그 뒤에 다시 재지 않았다.)
이 값은 개발용 PC에서 잰 권장 값이며 코드에는 넣지 않았다. 확정은 ADR-107대로 운영과 비슷한 환경의 측정으로 한다.

2,000건을 고른 까닭은 다음과 같다.

- 결과가 22~35 MB로 한도 100 MiB의 3분의 1 정도다. 체결이 잦은 거래가 섞여도 여유가 있다.
- 계산이 6~9분이다. 3,000건은 12~13분이고 거래 수의 제곱에 가깝게 는다. 크기보다 시간이 먼저 부담이 된다.
- 그래도 완전한 보장은 아니다. 2,000건을 평균 약 10초보다 촘촘히 거래하면 결과가 100 MiB를 넘을 수 있다(계산한 값). 그때는 정책대로
  `RESULT_PAYLOAD_TOO_LARGE`로 끝난다.

### 계산과 결과의 크기

측정할 때의 Compute `main`은 V2 결과를 만들지 않았다. 그래서 `1b36314`를 저장소 밖에 복사해 V2를 만들게 고친 것으로 쟀다. 입력은 합성이며 거래마다 체결 2개, 한 상품이다.
"절반"은 손실과 이익이 번갈아, "모두"는 전부 손실이다. 3~6개를 함께 돌렸고 각 한 번이다.

| 거래 수 | 손실 | 거래 간격 | 결과 | pair | 계산 process 최대 메모리 | 시간 |
|---:|---|---:|---:|---:|---:|---:|
| 1,000 | 절반 | 10분 | 10.8 MB | 500 | 108 MB | 59초 |
| 1,000 | 모두 | 10분 | 15.4 MB | 999 | 161 MB | 2분 |
| 1,000 | 절반 | 10초 | 44.1 MB | 500 | 235 MB | 68초 |
| 1,000 | 절반 | 2초 | **112.7 MB(한도 초과)** | 500 | 527 MB | 48초 |
| 2,000 | 절반 | 10분 | 21.7 MB | 1,000 | 283 MB | 6.3분 |
| 2,000 | 절반 | 1분 | 32.8 MB | 1,000 | 295 MB | 5.6분 |
| 2,000 | 모두 | 10분 | 30.8 MB | 1,999 | 484 MB | 8.3분 |
| 3,000 | 절반 | 10분 | 32.5 MB | 1,500 | 553 MB | 12.3분 |
| 3,000 | 절반 | 1분 | 49.2 MB | 1,500 | 572 MB | 12.6분 |

3,000건 두 줄과 2,000건 "모두"는 Python의 자릿수 제한을 끄고 쟀다. 켠 상태에서 2,000건 "모두"와 3,000건(10분)은 실패했다.

### 접수부터 삭제까지

같은 V2 사본을 실제 Compute API·Worker process로 띄우고, Go가 만든 입력으로 접수·계산·수신·발행·조회·삭제를 이어서 실행했다
([opt-in test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_measure_test.go)). 자릿수 제한은 껐다.

| 거래 수(손실 절반) | 간격 | 결과 | Compute | Go 수신·검증·저장 | 발행 | Go Worker 최대 메모리 | Book 삭제 |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 1,000 | 10분 | 14.6 MB | 2분 19초 | 8.1초 | 0.1초 | 66 MB | 4.9초 |
| 2,000 | 10분 | 29.2 MB | 8분 33초 | 2.3초 | 0.02초 | 101 MB | 3.1초 |
| 2,000 | 1분 | 35.5 MB | 6분 7초 | 2.7초 | 0.03초 | 102 MB | 5.1초 |

- Go 쪽은 기본 제한(결과 lease 15분, 전송 5분)에 여유가 크다. 1,000건의 수신이 더 느린 것은 다른 측정과 겹친 때문으로 보이며 확인하지 않았다.
- Review 응답은 28 KB, ReviewUnit page는 86 KB 이하다. 거래 수가 늘어도 거의 커지지 않는다.

## Compute의 자릿수 제한

Compute는 노출 변화 비율의 평균을 정확한 분수로 적는다. pair마다 분모가 달라 자릿수가 pair 수에 비례해 는다. Python 3.11은 4,300자리가 넘는 정수를
문자로 바꾸지 않으므로 `ValueError`가 난다. Worker는 이를 `ENGINE_INVARIANT_VIOLATION`, 재시도 불가로 끝낸다.

- 고치지 않은 `main` `1b36314`의 계산 함수에서 재현했다. pair 999개는 성공하고 1,499개는 실패한다. V1·V2와 상관없다.
- 실제와 비슷한 가격·수량 단위를 무작위로 만들어 같은 함수로 찾은 경계는 다음과 같다. 단위마다 세 번이다.

| 가격 × 수량 단위 | 실패하기 시작하는 pair 수 |
|---|---:|
| 가격 7자리 소수 × 정수 수량 | 811~837 |
| 가격 4자리 소수 × 0.01 | 843~883 |
| ETH(0.01 × 0.001) | 1,079~1,097 |
| BTC(0.1 × 0.001) | 1,282~1,310 |
| 가격 4자리 소수 × 작은 정수 수량 | 2,491~2,615 |

- pair는 대개 손실마다 하나 이하다. 모두 손실이고 30분 안에 다시 들어가면 거래 수와 거의 같다. 그래서 고치기 전의 상한을 가장 작은 경계 811보다 낮은 700으로 적었다.
- 거래 수 한도로 막을 문제가 아니다. Compute가 큰 정수를 문자로 바꾸게 하면 된다. 결과 계약에는 자릿수 한도가 없고 Go의 검증도 막지 않는다.

## 확인

- [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_trade_limit_test.go)가 `TR-ACC-ANALYSIS-051`을 실제 PostgreSQL에서 확인한다: 기간의 네 경계와
  1 microsecond 바깥, 열기만·닫기만·둘 다, 기간을 통째로 보유한 거래, 열린 거래, 다른 Revision의 거래, 한도와 같은 수, 거절 뒤 같은 key, 재호출·합류·실패 뒤 재요청.
- 같은 파일이 운영과 같은 조립을 TLS로 불러 `422`의 네 field와 message를 확인한다.
- [HTTP](../internal/modules/analysis/ownerhttp/ownerhttp_test.go)·[설정](../internal/platform/config/analysis_test.go)·[Use Case](../internal/modules/analysis/admission/internal/application/admit_test.go) unit test.
- 결함 20가지를 하나씩 넣었고 test가 모두 잡았다.

## 실행

2026-12-26, Windows 11, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55484`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지 않았고 Context·Compute checkout은 읽기만
했다. [U12](ANALYSIS_PIPELINE_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 썼다.

| 검사 | 결과 |
|---|---|
| gofmt, `go vet ./...`(Linux 대상도), `go build`, import 경계, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 595개(묶음 8개를 동시에) | 통과 581, 실패 0, 건너뜀 14 |
| 나머지 package 71개 | 통과 |

- 건너뛴 14개는 크기 측정, 실제 Compute 실행, 다른 test가 부르는 보조 process다. 결과 크기 측정은 따로 실행했다.
- 미실행: `go test -race`, Linux(CI), Compute 저장소가 만드는 V2와의 연결.

## 남은 것

- (완료) Compute의 V2 생산과 자릿수 제한 수정: [compute-api#142](https://github.com/refinvest-dev/compute-api/pull/142)·[#143](https://github.com/refinvest-dev/compute-api/pull/143).
- 운영과 비슷한 환경에서 다시 재고 한도 값을 확정하는 일. 실제 사용자의 거래 수와 손실 비율은 모른다.
- Core가 새 오류 code를 중계하는 일.
