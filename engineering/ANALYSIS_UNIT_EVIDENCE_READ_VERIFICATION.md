# 거래의 근거 조회 격리 구현 검증

Context [ADR-108](https://github.com/refinvest-dev/context/blob/6b0a1c7659a7ab0805b34089afa4467bc27e6e99/docs/TRADING_REVIEW_UNIT_EVIDENCE_POLICY.md)의 Go 몫을 구현했다(2026-12-28).
거래(ReviewUnit) 하나가 원본 CSV의 어느 행에서 나왔는지 읽는 조회와, 그 전제인 발행 전 검사 두 가지다. 규칙의 정본은 그 정책이다.

| operation | 내부 route | 위임 scope(`refinvest:trading-review:analysis:v1`) |
|---|---|---|
| `getOwnerReviewUnitEvidence` | `GET /internal/trading-review/v1/analysis-runs/{analysisRunId}/review-units/{reviewUnitId}/evidence` | `trading-review:analysis:review-unit-evidence:read` |

**운영 활성화가 아니다.** 기본 Main은 분석 HTTP를 조립하지 않는다. [선택 설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)의 `analysisReadEnabled`가 이 route도 열지만 기본
꺼짐이고, caller 권한 `getAnalysisUnitEvidenceAllowed`를 따로 줘야 한다. Core 중계([core-api#221](https://github.com/refinvest-dev/core-api/pull/221))와 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/29f6aef/docs/analysis-main-e2e.md)도 기본 꺼짐인 채로 끝났다(2026-12-28). 새 migration은 없다.

## 구현

| 위치 | 내용 |
|---|---|
| [Record 공개 contract](../internal/modules/tradingrecord/contract/analysisreview/analysisreview.go)·[Reader](../internal/modules/tradingrecord/analysisreview/internal/adapter/postgres/evidence.go) | `UnitEvidence`: 할당 한 page와 할당 밖 근거를 record·원본 행까지 읽는다 |
| [원본 재읽기 가능 여부](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/rawretention/rawretention.go) | ImportSession 조회와 같은 SQL을 함께 쓴다 |
| [Use Case](../internal/modules/analysis/resultquery/internal/application/evidence.go)·[membership Reader](../internal/modules/analysis/resultquery/internal/adapter/postgres/unit.go) | 다른 결과 조회와 같은 판정 뒤 membership 전부와 Record의 근거를 한 snapshot에서 읽는다 |
| [HTTP](../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/evidence.go) | route와 응답. page가 모자라거나 넘치면 보내지 않는다 |
| [위임](../internal/modules/tradingrecord/internal/port/outbound/authority/profile.go)·[설정](../internal/bootstrap/owner_runtime.go) | 전용 profile·scope와 caller 권한 |
| [분석 결과 검사](../internal/modules/analysis/publication/internal/domain/item.go)·[자료 읽기](../internal/modules/analysis/publication/internal/application/references.go) | 아래 첫 검사 |
| [정규화 결과 검사: 행](../internal/modules/tradingrecord/normalization/internal/domain/supplement.go)·[대조](../internal/modules/tradingrecord/normalization/internal/adapter/postgres/supplement.go) | 아래 둘째 검사 |

## 발행 전 검사

어기면 `EVIDENCE_REFERENCE_INVALID`이고 발행하지 않는다.

| 결과 | 전 | 지금 |
|---|---|---|
| 분석 결과 V2 | membership이 가리키는 할당·record·원본 행이 Revision에 있는지만 확인 | 세 목록이 그 거래의 근거 전체와 같아야 한다. 하나라도 빠지거나 다른 거래의 것이 섞이면 거절 |
| 정규화 결과 V2 | 할당 밖 근거의 수와 종류를 확인하지 않음 | 하나 이하이고 Position 요약이어야 한다 |

거래의 할당은 Revision의 manifest, record 목록은 정규화 결과의 보충 입력, 원본 행은 Revision의 record에서 읽는다. 받은 결과의 값으로 비교하지 않는다.
이 검사 전에 `SEALED`된 결과는 다시 검사하지 않는다. 분석 Worker를 켠 환경이 없어 그런 결과도 없다.

## 규칙

- `size`와 `total`은 할당 수다. 발행된 할당과 보충 입력의 근거 목록은 저장할 때 같은 `allocationId` 순서로 정렬·검증되므로 두 배열의 같은 구간이 한 page다.
  짝이 맞지 않거나 순서가 어긋나면 `500`이다.
- 할당의 금액은 발행된 값 그대로다. 보충 입력에는 값이 있어도 발행된 할당에 없으면 `null`이다.
- 할당 밖 근거는 어느 page에서나 읽는다. 그것이 어긋나면 모든 page가 `500`이고, 할당 하나가 어긋나면 그 할당이 있는 page만 `500`이다.
- `rawAvailability`와 `rawReparseAvailable`은 조회한 시각의 상태다. 파일마다 다를 수 있어 거래 내역 파일만 지우면 Position 요약의 행은 `AVAILABLE`로 남는다.
- 저장된 거래·주문 번호가 별칭 형식(`tra_…`·`ord_…`)이 아니면 원문일 수 있으므로 보여 주지 않고 `500`이다.
- 거래 ID가 `evidence`이거나 `/`를 담아도 된다. ID는 한 segment로 escape해서 받는다.

## 확인

- [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_evidence_read_test.go)는 운영과 같은 조립을 TLS로 부른다. 받은 결과의 모든 거래를
  size 1과 100으로 끝까지 읽어 payload·Revision에서 만든 기대값과 비교한다. page에서 모은 ID는 membership의 세 목록과 같다.
- 할당 23개인 거래의 page 경계, 범위 밖 page, code point와 UTF-16의 순서가 갈리는 ID, 원본 행 셋이 섞인 할당, 할당이 없는 거래.
- 원본이 보관 중, 기한 지남, 삭제 중, 삭제 실패, key 없음, 삭제됨일 때의 두 값.
- 저장이 어긋난 12가지(빠진 record, 다른 종류, 원문 번호, 다른 파일의 행 등)의 `500`.
- [공통 판정 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_read_test.go)가 여섯 조회에 같은 거절 순서와 scope 분리를 확인한다.
  Session·Book·Account 삭제가 조회의 문장 사이에 끝나도 그 조회는 처음 snapshot 전체를 보인다.
- 근거 하나를 뺀 분석 결과는 hash가 맞아도 Run이 실패하고 ACK를 만들지 않는다.
- [실제 API Main process](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_main_test.go)에서 기본 꺼짐, 켠 뒤의 `200`, 권한 없음의 `403`.
- 채택된 공개 OpenAPI의 `ReviewUnitEvidencePage`를 만족한다(opt-in, CI에서는 실행되지 않는다).
- 실제 Compute(`eb34100`)가 만든 분석 결과도 두 검사를 통과해 발행되고, 모든 거래의 근거가 payload·Revision과 같다([pipeline test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_compute_test.go), opt-in).
  Compute의 정규화 code가 만든 원장으로도 거래 60건(할당 2개씩)과 12건(150개씩)이 모두 같았다.
- 규칙에 결함 23가지를 넣어 test가 잡는지 확인했다. page의 끝과 시작, 소유자, 할당 밖 근거의 수와 종류, 원본 상태의 세 조건, 정렬, 중복 제거, membership, scope, 발행 전 검사 두 가지가
  들어 있다. 처음에는 넷을 놓쳤다. 셋(소유자, 요약이 둘, membership이 없는 거래)은 test를 더해 잡는다. 남은 하나는 저장에 없는 record를 먼저 거르는 확인이다. 빼도 종류 확인이 같은
  `500`으로 막아 결과가 같다.

## 응답 크기와 시간

할당 많은 거래 하나를 [opt-in test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_evidence_measure_test.go)로 쟀다. 결과에는 다른 거래 10,000건과 membership 60,000개가 함께
있다. 각 5회의 중앙값(최대)이며 TLS 권위 확인을 포함하고 응답 전송은 포함하지 않는다.

| 거래의 할당 | 기본 page(20) | size 100 | size 100, 마지막 page |
|---|---:|---:|---:|
| 1,000 | 26.7 ms (56.6) | 28.7 ms (33.5) | 32.7 ms (37.3) |
| 10,000 | 261 ms (311) | 263 ms (294) | 257 ms (267) |

- 응답은 size 20이 38 KB, size 100이 186 KB다. 원본 행의 열과 ID가 실제보다 짧은 값이라 [결정 자료의 계산](../docs/design/analysis-worker/review-unit-evidence.md#결론)(약 241 KB)보다 작다.
  Compute의 정규화 code가 만든 원장(거래 12건, 할당 150개씩)에서는 size 100이 234 KB, 43 ms였다.
- page마다 거래 전체의 두 배열을 읽으므로 시간은 page가 아니라 그 거래의 할당 수에 비례한다. 요청마다 할당한 메모리는 2.7 MB 이하, 바로 위의 원장에서는 3.9 MB다.
- 할당 table의 거래별 색인과 membership의 거래별 색인은 이 크기에서 필요하지 않아 더하지 않았다. 할당이 수만 개인 거래가 실제로 있으면 다시 잰다.

## 실행

2026-12-28, Windows 11, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55484`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지 않았고 Compute·Context checkout은 읽기만 했다.
[ReviewUnit 조회](ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 썼다.

| 검사 | 결과 |
|---|---|
| `gofmt`, `go build ./...`, `go vet ./...`(바꾼 module은 Linux 대상도), 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 603개(process 8개 동시) | 통과 587, 실패 1, 건너뜀 15 |
| 나머지 package 72개(위와 동시) | 통과 70, 실패 2(`internal/bootstrap`, `internal/platform/httpserver`) |
| 실제 Compute(`eb34100`) test, 크기 측정, 공개 schema 확인(환경 변수를 준 별도 실행) | 통과 |

- 통합 test의 실패 하나는 근거 자료를 더한 fixture에서 새 분석을 접수하던 test의 문제였다. 고친 뒤 통과했다. 전체 실행 뒤에 고치거나 더한 test는 그것만 다시 실행했다.
- 두 package의 실패는 이 PC의 listen 오류(os_error 10014)와 그에 따른 시간 초과다. 바꾸지 않은 `main`의 `internal/bootstrap`도 같은 test가 같은 시간 초과로 실패했다. `httpserver`는 다시 실행해
  통과했다. `internal/bootstrap`은 test 주소를 `::1`로 바꿔 하나를 뺀 전부가, 그 하나(`127.0.0.1`용 인증서를 쓴다)는 원래 주소로 통과했다.
- 건너뛴 test는 크기 측정, 실제 Compute 실행, 다른 test가 부르는 보조 process다.
- 미실행: `go test -race`, Linux(CI).

## 남은 것

- 운영 권위의 scope 등록과 권한 부여. 로컬 서비스 E2E는 CSV 행과 응답의 일치, 원본 삭제 뒤의 조회까지 통과했다.
- 운영과 비슷한 환경의 측정.
- 응답의 `sourceRowHash`는 저장된 값 그대로다. 계약의 정의가 달랐던 문제는 Context [ADR-109](https://github.com/refinvest-dev/context/blob/8c7c05f00d4cddd7538d24d0c4764dea01ae859f/docs/DECISIONS.md)가 실제 값에 맞춰 풀었다([C12](../docs/design/analysis-worker/source-row-hash.md)). Go는 바꾸지 않았다.
- 같은 CSV의 똑같은 체결 행 둘은 하나로 합쳐져 앞선 행만 보인다([알려 둘 한계](https://github.com/refinvest-dev/context/blob/6b0a1c7659a7ab0805b34089afa4467bc27e6e99/docs/TRADING_REVIEW_UNIT_EVIDENCE_POLICY.md#알려-둘-한계)).
