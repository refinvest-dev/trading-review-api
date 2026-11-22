# Application Tx 흐름 가독성 리팩터링

기준일: 2026-11-22. #102가 병합된 Go main `c51b00ce6de01bca9a438cd97628b5bb6f80ffa2` 기준이다.
[ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md)·[조립 정책](../docs/adr/0004-explicit-module-composition.md)의 Tx 소유권/실행 방식은 유지하고
[21번 읽기 규칙](../docs/architecture/21-coding-conventions.md#application의-tx-이름과-읽기-단위)을 현재 Application에 적용했다.

## 실제 변경

| 위치 | 변경 |
|---|---|
| [Account 생성](../internal/modules/tradingrecord/internal/application/account/create.go) | 최종 Claim/replay/Insert/Complete를 같은 파일의 createOrReplay로, 저장 검증을 validateInserted로 분리 |
| [Book 생성](../internal/modules/tradingrecord/internal/application/book/create.go) | 같은 Tx의 parent 검증·신규/replay·Insert/Complete와 저장 검증을 private 함수로 분리 |
| [Import 생성](../internal/modules/tradingrecord/internal/application/importing/application.go) | 최종 fence/parent/Domain.New/Insert/Complete를 private createOrReplay로 분리. 기존 validateInserted 사용 |
| [Import recovery](../internal/modules/tradingrecord/internal/application/importing/recovery.go) | Tx 함수 이름만 변경. 한 번의 bounded probe/exact clean miss/cleanup/UNKNOWN 계약 유지 |
| [Account 목록](../internal/modules/tradingrecord/internal/application/ownerquery/list_accounts.go)·[Book 목록](../internal/modules/tradingrecord/internal/application/ownerquery/list_books.go) | Tx 의존성 이름만 withTx로 변경 |
| [Account 조립](../internal/modules/tradingrecord/internal/composition/account.go)·[Book 조립](../internal/modules/tradingrecord/internal/composition/book.go)·[Import 조립](../internal/modules/tradingrecord/internal/composition/importing.go) | 기존 Tx bridge 지역 이름만 withTx로 변경 |

Account/Book 시험에서 private 필드를 교체하는 이름도 함께 변경했다. 새 시험/Go package·파일·interface·DTO·generic helper는 만들지 않았다.
총 Go 변경 파일은 11개다. 새 private 함수는 기존 Application 파일에 둔다. 책임 분리로 전체 줄 수는 늘지만 Execute의 단계 탐색은 짧아진다.
Execute는 Account 113→87줄, Book 141→91줄, Import 144→99줄이다. 줄 수는 관측이며 이후의 hard limit이나 품질 점수가 아니다.

## 보존한 경계

Application은 원자성 범위를 결정하고 두 생성 Tx 사이의 ID/pin/clock 준비를 계속 Tx 밖에서 수행한다.
각 생성 Execute의 사전/최종 Tx 두 개는 그대로이며, 전달받은 Store로 동작하는 helper는 자체 Tx를 시작하지 않는다.
Import의 준비 실패 probe는 별도의 기존 예산 안에서 수행하고 새 재시도/Tx를 추가하지 않았다.

helper의 Result와 callback 밖 result/replayed는 commit 전 잠정 값이다. withTx 오류 시 zero Result를 반환하고 성공한 뒤 응답한다.
이번에는 결과 반환형 Tx 함수·annotation/자동 wrapper·Context의 서비스/Tx lookup·중첩/savepoint·자동 DB retry를 도입하지 않았다.
Root 공개 API·Port 서명·Domain·SQL/Adapter·Runner·ID allocator·오류 registry·원 namespace/fingerprint/hash·go.mod/go.sum은 변경하지 않았다.
서로 다른 Account/Book/Import의 Guard·conflict 우선순위와 승인/저장 의미를 하나의 생성 엔진으로 합치지 않는다.

## 정적 대조

- 이름 변경만 한 파일 8개는 run/tx 식별자를 withTx로 대응시킨 뒤 전체 AST가 같다. test의 사례/기대값도 그대로다.
- 생성 세 흐름의 사전 Tx callback AST가 같고 Execute의 Tx 호출은 각각 두 개다.
- 기존 생성자/helper 10개의 AST를 이름 대응 후 대조했다. replay·view·parent Guard의 기존 코드를 보존했다.
- Account/Book의 긴 저장 검증 조건 두 개는 추출 전후 AST가 같다.
- 나머지 추적 source와 사용자/환경 파일 20개의 hash, 다른 다섯 저장소의 HEAD/branch·기존 수정/untracked를 보존했다.

이 대조가 새 helper 전체의 형식적 동등성 증명은 아니다. 최종 callback의 결과 전달 형태는 바뀌므로 실제 회귀 검증을 함께 수행한다.

## 실제 실행과 실패 기록

Windows Go 1.27.3·GOTOOLCHAIN=local·CGO_ENABLED=0, 필수 DB guard에서 실행했다.
PostgreSQL은 loopback refinvest_integration의 고유 disposable schema만 사용한다. 환경 값·credential은 출력/변경하지 않았다.

```text
go test -json -count=1 ./internal/architecture
go build ./cmd/...
go vet ./...
go test -json -count=1 -timeout=3m ./...
go test -json -p 1 -count=1 -timeout=3m -run <아래 실패 세 사례> ./internal/bootstrap ./internal/platform/httpserver ./internal/platform/identity
go test -json -p 1 -count=1 -timeout=3m ./...
go mod tidy -diff -modfile <로컬 LF 임시 modfile>
```

첫 package 병렬 전체 실행은 **실패**했다. 1,223 test/subtest pass·실패 leaf 3개/실패 package 3개·실제 test skip 0이었다.
관측된 실패는 다음과 같다.

- TestAPIUsesRealDatabaseTransactionAndClosesPoolAfterShutdown: Windows loopback listen의 invalid pointer address 오류.
- TestDrainWaitsForAcceptedHandlerBeforeReturning: 같은 listen 오류.
- TestPostgresSnowflakeSameNodeConcurrencyIsCoordinated: 동시 할당에서 allocator Unavailable. 중복 ID를 관측했다고 해석하지 않는다.

세 사례는 source 수정 없이 분리 실행에서 **3개 pass, fail/skip 0**이었다. 소켓/ID/Runner source는 변경하지 않았으며,
이 결과만으로 첫 실패의 정확한 OS/DB/부하 원인을 확정하거나 실패를 소거하지 않는다.

이어 package 직렬 전체 실행도 **실패**했다. 1,223 test/subtest pass·실패 leaf 2개/실패 package 2개·실제 test skip 0이었다.
Book의 TestBookConcurrentKeyNamespace/zone에서 blocker observation/cleanup 실패,
Import의 TestParentDeleteWaitsForCreationAndBlocksReplay에서 DB identity verification 실패를 관측했다.
직렬 실행을 전체 통과로 표시하지 않는다. Snowflake와 소켓 세 사례는 이 실행에서 통과했다.

실패 사례를 포함한 동일 focused 명령을 변경 전 main의 별도 checkout과 현재 source에 순서대로 실행한 결과는
각각 **9 test/subtest pass, fail/skip 0**이었다. 비교는 기본 생성 코드·기존 fixture를 수정하지 않고 수행했다.
이번 focused 비교에서 최초 실패를 재현하지 못했으므로 root cause가 확정됐다고 하지 않는다.
첫 package 병렬 실행의 tradingrecord 범위는 716개 pass·fail/skip 0이었다. 두 전체 실행의 실패 기록과 별도로 읽는다.

architecture 별도 31개, API/Worker build·전체 vet·Go 196개 format의 checkout 줄바꿈 정규화 비교·임시 modfile tidy를 통과했다.
로컬 race는 실행하지 않았으며 Linux 전체 race·필수 PostgreSQL과 정적 공급 계약은 정확 PR head CI로 따로 확인한다.
새 provider·HTTP/Worker·운영 DB migration/legacy·삭제/복합 재처리 업무·새 E2E/부하 수용은 이번 범위가 아니다.
