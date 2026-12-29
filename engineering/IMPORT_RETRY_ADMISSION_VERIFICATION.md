# Import 재시도 접수 격리 구현 검증

Context [ADR-110](https://github.com/refinvest-dev/context/blob/e992366ea31dddbeaa0d587490fd0c59721ec6a3/docs/trading-review/import/TRADING_REVIEW_IMPORT_RETRY_POLICY.md)의 Go 몫을 구현했다(2026-12-29).
`PROCESSING_FAILED`이며 재시도할 수 있는 ImportSession에, 같은 입력을 계산할 새 Run을 접수한다. 판정과 오류의 정본은 그 정책이다.

| operation | 내부 route | 위임 scope(`refinvest:trading-review:import:v1`) |
|---|---|---|
| `retryTradingImportSession` | `POST /internal/trading-review/v1/import-sessions/{sessionId}/retry` | `trading-review:import:retry` |

**운영 활성화가 아니다.** 기본 Main은 이 route를 열지 않는다. 새 migration은 없다.

## 선택 설정

- 보호된 owner 구성의 `importRetryEnabled`로 켠다. 검증 접수의 설정(`importValidateSettings`)과 pin catalog를 함께 쓰므로 `importValidateEnabled` 없이는 시작하지 않는다.
- `callers[]`의 `retryImportAllowed`를 `core-api`에만 준다. 검증 권한으로 재시도가 열리지 않고 그 반대도 같다.
- 접수 Tx는 Auth 소유의 `lock_trading_import_retry_member`를 쓴다. 검증 접수의 함수와 다른 함수다.

## 구현

| 위치 | 내용 |
|---|---|
| [공개 contract](../internal/modules/tradingrecord/contract/importretry/retry.go)·[조립](../internal/modules/tradingrecord/importing/retry.go) | command와 오류 |
| [접수](../internal/modules/tradingrecord/importing/internal/application/retry_session.go) | key 재호출, 상태, 원본, 실패의 재시도 가능 여부, version, 이전 Run의 순서로 판정한다 |
| [새 Run](../internal/modules/tradingrecord/internal/domain/normalizationrun/explicit_retry.go) | 이전 Run과 입력·결과 쌍이 같은지 다시 계산해 확인하고 `retryOf`를 남긴다 |
| [SQL](../internal/modules/tradingrecord/importing/internal/adapter/postgres/retry.go) | 이전 Run 읽기, 실패 표시 해제와 active Run 교체 |
| [HTTP](../internal/modules/tradingrecord/importing/internal/adapter/http/importsession/retry.go)·[위임](../internal/modules/tradingrecord/internal/adapter/inbound/delegation/retry_import.go) | body·query 거절, `410`의 `userAction`·`occurredAt` |

- 잠금 순서와 전환 gate, key 저장은 검증 접수와 같은 code를 쓴다. 두 operation은 key 공간이 다르다.
- 새 Run은 원래 입력과 결과 쌍을 그대로 쓰고 재시도·전달 정책만 현재 설정을 따른다. 이전 Run은 고치지 않는다.
- 만료·삭제된 원본을 저장된 실패보다 먼저 본다. 원본이 만료돼 실패한 Session의 소유자는 `409`가 아니라 다시 업로드하라는 `410`을 받는다.

## 확인

- 접수 한 번에 새 Run·attempt·dispatch·감사 기록·key가 함께 생기고, 거절 17가지는 어느 행도 바꾸지 않는다.
- 같은 key와 다른 key의 동시 요청은 Run 하나로 모인다. commit 응답을 잃은 뒤의 재호출, 다시 실패한 뒤의 같은 key와 새 key도 확인한다.
- Raw-only 삭제와의 두 순서, 회원 차단 대기, 전환 중지, 다른 Member, 회수된 pin.
- 실제 Go Worker code가 재시도한 Run을 새 job으로 제출하고 발행한다. 실패한 Run의 늦은 결과는 발행되지 않는다. Session·Book·Account 삭제는 이어진 Run을 모두 지운다.
- 지문은 Core가 만든 고정 vector와 같다.
- 결함 18개를 하나씩 심었고 모두 test가 잡았다.

## 실행

2026-12-29. 이 PC의 loopback socket 오류 때문에 test 실행 파일을 Linux container에서 돌렸다. 전용 PostgreSQL 16(`refinvest_integration`)이며 기존 DB는 쓰지 않았다.

| 검사 | 결과 |
|---|---|
| `gofmt`, `go build ./...`, `go vet ./...`, 문서 링크 | 통과 |
| 전체 test(Linux container). `importcreate`·`bookdeletion` 통합 test 포함 | 73개 package 통과. 나머지 3개는 container에 Go 도구가 없어 실패했다 |
| 위의 3개(`experiments/transactions`, `.../modulebound`, `internal/architecture`)를 Windows에서 다시 실행 | 통과 |

- 미실행: `go test -race`, PostgreSQL 17에서의 통합 test. 둘 다 CI가 실행한다.

## 서비스 E2E

integration의 `-CoreMode import-retry`에서 시나리오 10개가 계약 검사와 함께 통과했다(2026-12-29, 로컬 Windows의 임시 schema). 운영 수용이 아니다.
이 Go `b5c5104`를 Core 중계, Go Normalization Worker, 실제 Compute와 연결했다.

- 실제 Compute가 용량 부족으로 거절해 Worker가 5번을 다 쓴 Session을 재시도했다. 새 Run만 발행됐고 실패한 Run에는 Compute 작업도 Revision도 없다.
- key 두 개를 세 번씩 동시에 보내도 Run은 하나다. 회원 차단, 권한 회수, Go 중단에서는 아무것도 쓰지 않는다.
- 시험할 때 Core와 integration의 변경은 병합 전이었다.

## 남은 것

- Core의 [중계와 Auth 권한](https://github.com/refinvest-dev/core-api/blob/main/engineering/IMPORT_RETRY_RELAY.md) 병합, 운영 Auth의 컬럼·함수 설치와 Go role 권한.
- 활성화 시점. ADR-110은 검증 접수와 Normalization Worker가 켜진 뒤에만 켜도록 한다.
- 재시도 예산(`importValidateSettings`)의 운영 값.
