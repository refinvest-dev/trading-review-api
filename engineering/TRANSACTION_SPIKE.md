# PostgreSQL 트랜잭션 후보 실험

검증일: 2026-11-07. G01의 첫 실행 증거다. 명시 scope와 Tx-bound capability의 호출부·수명을
비교했으며 운영용 transaction abstraction 채택 ADR은 아니다. context ADR-072와 기존 제품
계약은 변경하지 않는다. ADR-073은 여전히 초안이며 G04도 열려 있다.

## 실행 환경과 격리

- module: `github.com/refinvest-dev/trading-review-api`, Go 1.27.3, pgx v5.12.0.
- 로컬: Windows amd64, PostgreSQL 17, loopback의 `refinvest_integration`.
- 테스트가 생성한 무작위 `tr_tx_<24 hex>` schema와 fixture table만 사용·제거했다.
- 기존 Core/Compute table·migration·회원 데이터·Object Storage는 수정하지 않았다.
- [실험 코드와 실행법](../experiments/transactions/README.md). 운영 API/Worker는 아직 없다.

## 비교한 경계

두 후보는 **같은 Runner와 SQL**을 사용한다. 서로 다른 engine의 독립 검증이나 성능 비교로
해석하지 않는다. SQL fixture는 정본 TradingRecord/Analysis Aggregate·멱등 fingerprint·ACK
payload를 구현하지 않는다. outbox row는 결과와 outbox가 함께 commit되는지만 검증한다.

| 기준 | 명시 opaque scope | Tx-bound capability |
|---|---|---|
| 참여 메서드 | `Start(ctx, scope, key)` | `Start(ctx, key)` |
| 실제 Tx 연결 | scope를 adapter까지 전달 | binding 시 scope를 숨김 |
| 업무 호출부의 기술 타입 | 공유 scope 타입이 필요 | callback은 작은 Record/Analysis capability만 받음 |
| 추가 조립 | scope 전달 | Tx별 capability binding |
| 유출 위험 | scope를 callback 밖에 보관 가능 | capability도 밖에 보관 가능 |
| 수명 강제 | runtime active 검사 | 같은 active 검사로 종료 후 호출 거절 |

명시 scope의 공유 기술 패키지는 실험 안의 의도적인 의존이다. production contract→platform
금지의 예외를 승인하지 않는다. capability가 type system만으로 Tx 수명을 보장한다고도 하지 않는다.
`unit.Unit.Run`은 두 capability를 소비하는 callback을 조립하는 최소 예시다. 실제 서비스에서
모든 모듈을 모은 거대한 UoW를 만들 근거가 되지는 않는다.

## 실제 검사 결과

다음 로컬 검사는 `TRADING_REVIEW_REQUIRE_DB=1`로 실행했다. DB 설정 누락에 의한 skip이 없다.

```text
go mod tidy
gofmt -w experiments의 Go 파일
go vet ./...
CGO_ENABLED=0 go test -count=1 -timeout=3m -json ./...
```

위 환경 변수 표기는 실행 옵션 설명이다. PowerShell의 설정 구문은 별도로 적용했다.
format/vet 통과. JSON의 test pass event는 부모 3개 포함 29개, 말단 검사 26개이며
test skip/fail은 0개다. `[no test files]` package 표시는 개별 테스트 skip과 구분했다.

| 실제 DB 시나리오 | 결과 |
|---|---|
| 성공 + 동일 key 재호출 | 각 fixture row 1개, Record/Analysis의 `txid_current()` 동일 |
| Record 저장 후 Analysis 단계 실패 | 결과·멱등 키·outbox 전부 rollback |
| 두 결과 저장 후 callback 오류 | 원인 보존, 전부 rollback |
| commit 전 별도 connection 조회 | 미공개, commit 뒤에만 관측 |
| write 후 callback Context 취소 | cancellation 반환, 전부 rollback |
| callback panic | 원래 panic 값 전파, 전부 rollback |
| 전파된 Context로 중첩 Runner 호출 | 중첩 오류 |
| Tx 누락·종료 scope/capability/Context | 오류, Pool fallback/추가 저장 없음 |
| 별도 pool에 속한 adapter 참여 | 오류, 기존 pool과 같은 DB여도 pool identity 불일치 거절 |
| scope가 없는 capability-only callback의 성공/실패 | 함께 commit 또는 함께 rollback |
| 실제 commit 후 응답 오류 모사 | UNKNOWN과 원인 유지, 같은 key로 committed row 재확인 |
| aborted transaction의 commit | `pgx.ErrTxCommitRollback`, UNKNOWN과 구분 |
| deferred FK의 commit 실패 | SQLSTATE `23503`, UNKNOWN과 구분·row 없음 |

`TestTransactionCandidates`의 10개 하위 시나리오는 두 후보에 각각 적용했다.
capability-only callback은 별도 검사다.
nil/zero scope의 I/O 전 거절과 production 코드의 실험 package import 금지도 검사했다.
후자는 실험 격리 검사이며 전체 production 계층의 import graph 검사를 구축했다는 뜻은 아니다.

## Race 실행과 CI

로컬 `go test -race`는 테스트 함수 진입 전 `0xc0000139`로 종료됐다. Go 1.27.3과 로컬
MinGW GCC 8.1.0 환경에서 확인했으며 정확한 loader 원인은 확정하지 않았다. 일반 테스트
성공을 race 성공으로 보고하지 않는다. 시스템 compiler·PATH는 변경하지 않았다.

[transaction-spike workflow](../.github/workflows/transaction-spike.yml)는 Linux의 PostgreSQL 17
service에서 format/module drift/vet와 `go test -race -count=1 -timeout=3m ./...`를 실행한다.
원격 성공 여부는 PR의 실제 Actions 결과로 확인한다. workflow 파일 추가만으로 성공을 주장하지 않는다.

## 판단과 남은 gate

다음 production 설계에서는 **Tx-bound capability를 우선 구체화**하는 편이 현재의 공개 contract
규칙과 잘 맞는다. 두 후보의 DB 정합성 우열은 이번 실험에서 확인되지 않았다. 선택 근거는
공통 scope를 업무 계약에서 숨기는 점과 binding 비용이며, 성능 우위가 아니다.

G01은 일부 실행 검증을 확보했으나 최종 채택 전 다음을 남긴다.

1. 실제 모듈 root/facade와 소비자 port에 binding을 적용하고 별도 commit 권한이 없는지 검증.
2. 실제 네트워크 응답 유실·backend 종료·취소 대 commit 경합·rollback 실패의 복구/관측.
3. DB-only deadlock/serialization 재시도 범위와 budget. UNKNOWN은 맹목적 재실행과 분리.
4. 선택한 방식의 수명·오류·조립 계약을 Go 구현 ADR에 기록.

Context는 private key의 중첩/종료 guard에만 사용하고 Tx lookup에는 사용하지 않았다.
callback Context 전파를 버리고 Background로 새 Runner를 시작하면 중첩 검사를 우회할 수 있다.
동일 Tx의 goroutine 사용 금지는 설계 규칙이며 이 Runner가 goroutine identity를 검사하지 않는다.
active의 atomic 사용이나 race 성공은 pgx.Tx의 병렬 안전성을 보장하지 않는다.

G02의 삭제 대 발행 잠금·요청 시점 count/checklist, G03의 실제 재처리 child/포인터와 G06의
기존 DB catalog/history는 이번 fixture로 검증하지 않았다. API/config/logging/health/shutdown과
snapshot 전파·서비스 E2E도 별도 후속 작업이다.

## 근거

- [Go 공식 다운로드](https://go.dev/dl/): 로컬 portable archive의 공식 SHA256 확인.
- [pgx v5.12.0](https://pkg.go.dev/github.com/jackc/pgx/v5@v5.12.0)
- [pgxpool BeginTx](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Pool.BeginTx)
- [트랜잭션 설계](../docs/architecture/03-transactions.md), [구현 gate](ARCHITECTURE_REVIEW.md)
