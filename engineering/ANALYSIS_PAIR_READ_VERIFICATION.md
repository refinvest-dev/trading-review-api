# 손실·다음 진입 pair 저장과 목록 조회 격리 구현 검증

Context [ADR-107의 pair 조회](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md#3-pair-조회)를 Go에 구현했다(2026-12-26). 결과를 받을 때 pair를 따로 저장하고 page로 읽는다.
[결과 V2 검증](ANALYSIS_RESULT_V2_VERIFICATION.md)의 다음 단계다. (후속: [접수의 거래 수 한도](ANALYSIS_TRADE_LIMIT_VERIFICATION.md)를 구현해 ADR-107의 Go 몫이 끝났다.)

| operation | 내부 route | 위임 scope(`refinvest:trading-review:analysis:v1`) |
|---|---|---|
| `listOwnerExposureChangePairs` | `GET /internal/trading-review/v1/analysis-runs/{analysisRunId}/metrics/{metricId}/pairs` | `trading-review:analysis:metric-pairs:list` |

**운영 활성화가 아니다.** 기본 Main은 분석 HTTP를 조립하지 않는다. [선택 설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)은 기본 꺼짐이다. Core 중계는 없다.
이 기록을 쓸 때는 Compute가 V2 결과를 만들지 않아 실제 Compute의 결과로는 확인하지 못했다. (후속 2026-12-26: [compute-api#142](https://github.com/refinvest-dev/compute-api/pull/142)·[#143](https://github.com/refinvest-dev/compute-api/pull/143) 뒤 확인했다.)

## 구현

| 위치 | 내용 |
|---|---|
| [`analysis/0015`](../migrations/analysis/0015_result_pairs.sql) | `trading_analysis_result_pairs`: Run, 결과 안의 순번, 공개 pair JSON |
| [검증](../internal/modules/analysis/publication/internal/domain/exposure.go)·[저장](../internal/modules/analysis/publication/internal/application/stage.go) | 검증을 통과한 pair에서 `baselineGroupId`만 뺀 canonical JSON을 2,000개씩 저장한다 |
| [Run 정리](../internal/modules/analysis/deletion/internal/adapter/postgres/runcleanup/runcleanup.go) | 삭제와 부재 확인이 읽는 table 목록에 추가 |
| [Use Case](../internal/modules/analysis/resultquery/internal/application/pair.go)·[Reader](../internal/modules/analysis/resultquery/internal/adapter/postgres/pair.go) | U13의 공통 판정(`find`) 뒤에 `pairCount`, 저장한 수, page를 한 문장에서 읽는다 |
| [HTTP](../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/pair.go) | route와 응답 |
| [위임](../internal/modules/tradingrecord/internal/port/outbound/authority/profile.go) | 전용 profile·scope와 caller 허용 flag |
| [조립](../internal/bootstrap/analysis_http.go) | `NewAnalysisHTTP`가 여덟 operation을 제공한다. Main은 [설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)으로 켤 때 같은 route를 공용 gate 뒤에 둔다 |

## 적용 순서

`analysis/0015`는 `0012` 뒤에 적용한다. 다음은 이 table이 없으면 실패하므로 **이 release를 배포하기 전에** 적용해야 한다.

- `analysis` Worker의 결과 저장과 pair 조회
- `book-deletion`·`account-deletion`·`import-session-deletion` Worker. 분석 결과가 없어도 삭제할 때 이 table을 읽는다

어느 환경에도 아직 적용하지 않았다. 이 migration 전에 저장한 결과에는 pair row가 없다. `pairCount`가 0이 아니면 그 결과의 pair 조회는 `500`이다.
발행된 결과가 없어 backfill은 만들지 않았다.

## 규칙

- 순서는 결과의 정렬 key `(lossId, entryId, currency)`의 UTF-16 순서다. 검증이 이 순서와 중복 없음을 이미 확인하므로 정렬 key를 따로 저장하지
  않고 결과 안의 순번을 쓴다.
- `total`은 Metric의 `pairCount`다. 저장한 수가 다르거나 순번 중간이 비면 어느 page든 `500`이다.
- `metricId`가 `INITIAL_EXPOSURE_CHANGE_AFTER_LOSS`가 아니면 없는 Run이어도 `400`이다. 권한이 없는 Member에게는 `403`이 먼저다.
- Metric이 `AVAILABLE`이 아니어도 pair를 보여 준다.
- pair의 숫자는 Compute가 보낸 글자 그대로다. 이전 거래는 수(`baselineEpisodeCount`)만 보낸다.
- 판정 순서, 오류, `no-store`, page 입력은 다른 결과 조회와 같다.

## 확인

- [고정 V2 vector](../internal/modules/analysis/publication/internal/domain/testdata/result-integrity-v2.json)의 pair 셋이 순서와 값 그대로 나온다.
- [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_pair_read_test.go)는 운영과 같은 조립을 TLS로 부른다. 받은 payload의
  pair와 page를 이은 결과가 같다(`TR-ACC-ANALYSIS-053`의 Go 몫).
- [공통 판정 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_read_test.go)가 다섯 조회에 같은 거절 순서와 scope 분리를 확인한다.
- Session·Book·Account 삭제가 조회의 문장 사이에 끝나도 그 조회는 처음 snapshot 전체를 보인다. 삭제 뒤에는 pair row가 남지 않는다.
- 결과 저장의 어느 commit이 유실돼도 다시 저장한 pair가 겹치거나 빠지지 않는다. pair 4,003개는 세 transaction에 나뉘어도 순번이 이어진다.
- 결함 24가지를 하나씩 넣었다. 처음에 하나(중간이 빈 순번을 다른 page에서 알아차리는지)를 놓쳐 test를 더했고, 지금은 모두 잡는다.
- 채택된 공개 OpenAPI의 `ExposureChangePairPage`를 만족한다(opt-in, CI에서는 실행되지 않는다).

## 응답 크기

pair 100개인 page는 약 93 KB다. page 크기가 상한이라 거래 수로 커지지 않는다. SQL로 만든 결과를
[opt-in test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_pair_read_test.go)로 쟀다. 각 5회의 중앙값(최대)이며 TLS 권위 확인을
포함하고 응답 전송은 포함하지 않는다.

| 결과의 pair 수 | 첫 page | 마지막 page |
|---|---:|---:|
| 5,000 | 9.2 ms (42.8) | 6.4 ms (8.0) |
| 50,000 | 15.7 ms (38.2) | 14.1 ms (15.4) |

- 요청마다 할당은 약 2 MB, heap 증가는 1.7 MB 이하다.
- 모든 page가 저장한 수를 세므로 시간은 pair 수에 따라 는다.
- 숫자의 자릿수에는 계약상 한도가 없다. 위 값은 고른 모양의 측정이며 이론상 최대가 아니다.

## 실행

2026-12-26, Windows 11, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55484`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지 않았고
Context checkout은 읽기만 했다. [U12](ANALYSIS_PIPELINE_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 썼다. 코드는 `main` `f9f2fc6` 위다.

| 검사 | 결과 |
|---|---|
| gofmt, `go vet ./...`(바꾼 module은 Linux 대상도), `go build`, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 592개(묶음 8개를 동시에) | 통과 578, 실패 0, 건너뜀 14 |
| 나머지 package 71개 | 통과 |

- 건너뛴 14개는 크기 측정, 실제 Compute 실행, 다른 test가 부르는 보조 process다. pair 측정은 따로 실행했다.
- 미실행: `go test -race`, Linux(CI), V2를 만드는 실제 Compute와의 연결.

## 남은 것

- (완료) Compute의 V2 생산과, 실제 Compute 결과의 pair 저장·조회 확인: [compute-api#142](https://github.com/refinvest-dev/compute-api/pull/142)·[#143](https://github.com/refinvest-dev/compute-api/pull/143).
- Core 중계(2 MiB 한도)와 실제 권위의 수용. 접수를 열기 전에 다섯 결과 조회 모두 필요하다.
