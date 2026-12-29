# 장부 Revision 조회 격리 구현 검증

Context [ADR-103](https://github.com/refinvest-dev/context/blob/8c7c05f00d4cddd7538d24d0c4764dea01ae859f/docs/trading-review/ledger/TRADING_REVIEW_LEDGER_READ_POLICY.md)의 Go 몫을 구현했다(2026-12-28).
발행된 장부 Revision을 Book별 목록과 단건으로 읽는다. 필드의 출처와 판정 규칙의 정본은 그 정책이다.

| operation | 내부 route | 위임 scope(`refinvest:trading-review:ledger:v1`) |
|---|---|---|
| `getLedgerRevision` | `GET /internal/trading-review/v1/ledger-revisions/{ledgerRevisionId}` | `trading-review:ledger:revision:read` |
| `listLedgerRevisions` | `GET /internal/trading-review/v1/books/{bookId}/ledger-revisions` | `trading-review:ledger:revisions:list` |

**운영 활성화가 아니다.** 기본 Main은 두 route를 열지 않는다. Core 중계와 서비스 E2E는 [로컬에서 통과했고](#서비스-e2e와-한도-제안-2026-12-29) 병합했다. 새 migration은 없다.

## 선택 설정

| 보호된 owner 구성 | 여는 operation | `callers[]`의 권한(`core-api`만) |
|---|---|---|
| `ledgerRevisionGetEnabled` | 단건 | `getLedgerRevisionAllowed` |
| `ledgerRevisionListEnabled`와 `ledgerRevisionListResponseBytes` | 목록 | `listLedgerRevisionsAllowed` |

- 둘은 따로 켠다. 권한은 하나의 operation만 열고, 그 operation이 꺼져 있으면 시작하지 않는다.
- `ledgerRevisionListResponseBytes`는 목록을 켤 때만 받으며 필수다. 1 byte부터 128 MiB까지의 정수다. 기본값은 없다.

## 구현

| 위치 | 내용 |
|---|---|
| [공개 contract](../internal/modules/tradingrecord/contract/ledgerrevision/revision.go)·[조립](../internal/modules/tradingrecord/ledgerread/ledgerread.go) | `Get`, `List`와 결과 값, 오류 |
| [판정 규칙](../internal/modules/tradingrecord/ledgerread/internal/domain/revision.go) | 관측 기간, 완전성, record가 가리키는 상품 조건 |
| [SQL](../internal/modules/tradingrecord/ledgerread/internal/adapter/postgres/query.go)·[저장 행 확인](../internal/modules/tradingrecord/ledgerread/internal/adapter/postgres/decode.go) | 소유자·상위 상태·Session 삭제·항목·정확한 total을 한 문장으로 읽는다 |
| [HTTP](../internal/modules/tradingrecord/ledgerread/internal/adapter/http/ledgerrevision/response.go) | 목록 항목과 단건은 같은 bytes다. 한도는 응답 status를 쓰기 전에 확인한다 |
| [위임](../internal/modules/tradingrecord/internal/port/outbound/authority/profile.go)·[설정](../internal/bootstrap/owner_runtime.go) | operation별 profile·scope·caller 권한 |

## 저장된 행의 처리

- 값을 만들 수 없는 Revision은 건너뛰거나 채우지 않는다. 단건도, 그 Revision이 들어간 page도 `500`이다.
- 저장된 record 수·거래 수가 실제 행 수와 다르거나, 입력 identity가 다른 Book·Session을 가리키거나, 두 version set이 공개 모양과 다르면 `500`이다.
- 품질 보고가 1 MiB를 넘는 Revision은 저장 오류가 아니므로 `503`이다. ImportSession 조회와 같은 크기다. 이 조회로는 그 Revision과 그것이 들어간 page를 볼 수 없다.
- 목록이 응답 한도를 넘으면 `503`이며 자르지 않는다.
- 목록은 응답을 다 쓸 때까지 자기 자리를 하나 차지한다. 단건은 그 자리를 쓰지 않는다.

## 확인

- [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/ledger_revision_read_test.go)는 정규화 결과를 실제 수신·발행 code로 저장한 뒤 TLS로 읽는다.
  V1과 V2 모두, 보낸 결과 문서와 저장된 Run에서 만든 기대값과 전체 필드가 같다. page 경계와 범위 밖 page도 확인한다.
- 원본 파일 삭제·만료 뒤에도 읽힌다. Session 삭제 접수·기록은 목록과 `total`에서 빠지고 단건은 `410`, Book·Account의 삭제와 보관은 둘 다 `410`이다.
  어느 상태에서나 다른 Member와 없는 ID는 `404`다.
- 저장이 어긋난 19가지와 1 MiB를 넘는 품질 보고. 같은 Book의 다른 Revision은 단건으로 계속 읽힌다.
- 거래 상태 조합별 완전성과 거래가 없는 Revision의 `INDETERMINATE`.
- 다른 operation의 token, 다른 scope를 답한 권위, 거절된 Member는 원장 문장을 하나도 실행하지 않는다. 조회마다 원장 문장은 하나다. 격리 수준이 READ COMMITTED가 아니면 거절한다.
- [HTTP test](../internal/modules/tradingrecord/ledgerread/internal/adapter/http/ledgerrevision/handler_test.go): 정확한 응답 한도와 1 byte 부족, 큰 total, 잘못된 ID·query·본문, 오류별 status, 목록 자리의 수명.
- [Main 설정 test](../internal/bootstrap/ledger_revision_runtime_test.go): 기본 꺼짐, 단건만, 목록만, 한도의 경계와 짝이 맞지 않는 설정. Main의 조립 code를 부르며 별도 API process로는 실행하지 않았다.
- 채택된 공개 OpenAPI의 `LedgerRevision`·`LedgerRevisionPage`를 만족한다(opt-in, CI에서는 실행되지 않는다).
- 소유자, 삭제 상태, 정렬, total, 저장 행 확인 등에 결함 23가지를 넣었다. 22가지를 test가 잡았다. 남은 하나는 앞의 검사와 겹치는 조건이라 빼도 결과가 같았고, 그 조건은 지웠다.
  version set에 모르는 필드를 허용하는 결함으로 바꾸면 잡는다.

## 가장 큰 page

Revision 100개인 Book을 만들어 [opt-in test](../internal/modules/tradingrecord/tests/integration/importcreate/ledger_revision_measure_test.go)로 쟀다. 각 한 번이며 TLS, 권위 확인, 응답 전송을 포함한다.
메모리는 같은 process의 test client까지 더한 heap 증가의 최댓값이다.

| Revision 하나의 모양 | 단건 | 20개 | 100개 | 100개 두 요청 동시 |
|---|---:|---:|---:|---:|
| record 6, 거래 1, 품질 문제 0 | 3.2 KB, 16 ms | 63 KB, 9 ms | 315 KB, 24 ms, 1 MiB | 40 ms, 3 MiB |
| record 2,000, 거래 200, 품질 문제 100 | 9.5 KB, 85 ms | 189 KB, 414 ms | 946 KB, 1.7 s, 3 MiB | 1.5 s, 5 MiB |
| record 6, 거래 1, 품질 문제 15,000(한도 가까이) | 948 KB, 141 ms | 19 MB, 2.1 s | **95 MB, 9.8 s, 197 MiB** | 9.6 s, 434 MiB |

- 상품은 record 전체에서 찾으므로 시간은 page의 record 수에 비례한다. record 20만 개인 page가 약 1.7초다. 더 큰 장부는 재지 않았다.
- 품질 보고가 모두 한도까지 차도 100개는 128 MiB 안에 든다. 다만 10초 가까이 걸리고 메모리를 200 MiB가량 쓴다.
- 이 값은 로컬 관찰이다. 정책이 요구한 응답 한도와 timeout은 Core를 거쳐 잰 [아래의 제안](#서비스-e2e와-한도-제안-2026-12-29)을 따로 두었다.

## 실행

2026-12-28, Windows 11, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55484`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지 않았고 Context checkout은 읽기만 했다.
이 PC의 listen 오류를 피하려고 [ReviewUnit 조회](ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 썼다.

| 검사 | 결과 |
|---|---|
| `gofmt`, `go build ./...`, `go vet ./...`(tradingrecord·bootstrap은 Linux 대상도), 문서 링크 | 통과 |
| `importcreate` 통합 test 337개(process 5개 동시) | 실패 없음. opt-in인 실제 Compute 실행과 크기 측정은 건너뜀 |
| `bookdeletion` 통합 test 274개(process 8개 동시) | 통과 |
| 나머지 package 74개 | 통과 |
| 크기 측정, 공개 schema 확인(환경 변수를 준 실행) | 통과 |

- `bookdeletion`은 처음에 위의 다른 묶음과 함께 한 process로 돌려 package 전체의 10분 제한에 걸렸다. 나눠서 다시 실행한 결과가 위의 값이다.
- 미실행: `go test -race`, Linux(CI), 실제 Compute.

## 서비스 E2E와 한도 제안 (2026-12-29)

Core의 중계와 integration의 `-CoreMode ledger-revision` 시험을 더했다. 이 Go `bade73f`를 바꾸지 않고 시나리오 14개가 계약 검사와 함께 통과했다. 로컬 Windows의 임시 schema이며 운영 수용이 아니다.
시험한 commit은 Core `613af46`, integration `fed9f6e`이며 둘 다 병합했다([core-api#227](https://github.com/refinvest-dev/core-api/pull/227), [integration#111](https://github.com/refinvest-dev/integration/pull/111)).

- 업로드한 거래에서 발행된 Revision이 원본 파일, 가져오기 설정, 저장된 행과 같다. page, 권한, 회원 차단·Book 삭제와 겹친 조회도 확인했다.
- 이 API에 결함 6개를 하나씩 심은 실행 파일은 모두 실패로 드러났다. 관측 구간, 시간대, page 위치, 응답 한도, Book 소유자, Book 삭제의 결함이다.

켜기 전에 정할 값의 제안이다. 확정이 아니다.

| 설정 | 제안 |
|---|---|
| `ledgerRevisionListResponseBytes` | 128 MiB(Core `page-bytes`도 같음) |
| Core `staging-bytes` | 256 MiB. 두 건을 동시에 받고 셋째는 `503` |
| `requestTimeout` | Go 29초, Core 30초. `TRADING_REVIEW_WRITE_TIMEOUT`은 40초로 시험했다 |

약 95 MB인 100개 page는 Core를 거쳐 한 요청 15.4~20.2초, 두 요청 동시 16.8~25.8초였다(네 번 실행). 가장 느린 값은 다른 작업이 함께 돌던 실행이다. 30초의 여유는 크지 않다.
Core의 요청 timeout은 owner 중계 전체가 함께 쓰므로, 올리면 다른 중계의 대기 상한도 늘어난다.

## 남은 것

- 운영 권위의 scope 등록과 권한 부여.
- 위 한도와 timeout의 확정, 운영과 비슷한 환경과 더 큰 장부의 측정.
- 활성화 전에 운영 DB의 기존 Revision이 모두 이 출처로 만들어지는지 확인하는 일(ADR-103).
