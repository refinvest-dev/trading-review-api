# CreateBook 격리 구현·검증

> ADR-090 후속 [Member 권한·레거시 재호출·커밋 유실 검증](BOOK_CREATION_AUTHORITY_RECOVERY_VERIFICATION.md)이 이 초기 기록의 승인/복구 공백을 갱신한다.

검증일: 2026-11-17. 기준 main `c76f063eef5bea32c036ba81d4c301de045263be`(Go #83 병합).
[착수 검토](../docs/design/book-create-implementation.md)의 권고 범위로 진행한 **Application·PostgreSQL 저장 경로**다.
Core에 없는 부모·자식 metadata 시각 비교를 제거했다. HTTP·실제 Member 권위·DB/운영 인계는 활성화하지 않았다.

## 실제 구현 경로

| source | 책임 |
|---|---|
| [Command/Result](../internal/modules/tradingrecord/contract/bookcreate/create.go) | 검증 경로의 identity·업무 입력과 현재 metadata. Domain/SQL/HTTP 타입 미노출 |
| [Application](../internal/modules/tradingrecord/internal/application/book/create.go) | 입력·필수 owner 확인·parent/claim/replay·생성·commit 이후 Result |
| [요청 identity](../internal/modules/tradingrecord/internal/application/book/identity.go) | owner+createTradingBook+key, Core 순서의 6개 fingerprint 입력·byte-length/NUL/SHA-256 |
| [Store/Tx port](../internal/modules/tradingrecord/internal/port/outbound/persistence/book_creation.go) | 실제 소비하는 Lookup/Claim·parent/Book Load·Insert/Complete와 작은 Tx 함수 |
| [PostgreSQL](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/book/store.go) | 동일 Scope·namespace/parent/Book 순서, 현재 tombstone·관계, RETURNING·NULL/완료 0건 처리 |
| [module 조립](https://github.com/refinvest-dev/trading-review-api/blob/e0edf30a0342d70f231faae1e1660023312b2292/internal/modules/tradingrecord/book_wiring.go) | Runner binding·필수 ID/clock/authority 능력, business commit UNKNOWN 분류. 함수 값 반환, route 미연결 |
| [Book Domain](../internal/modules/tradingrecord/internal/domain/book/book.go)·[zone](../internal/modules/tradingrecord/internal/domain/book/timezone.go) | 자체 시각 불변식·생성/복원·참조 복사 유지, parent 시각 비교 제거·실제 Application 소비를 위한 ValidReviewTimezone 제공 |

Aggregate struct 우선·직접 private field·얕은 기능 package·unit 인접/통합 테스트 별도 배치 기준을 따른다.
거대 Repository/UoW·BaseService·계층별 Module·사용하지 않는 빈 package를 추가하지 않았다.
기존 Account 구현과 IANA 이름 목록(598개·기존 hash)은 보존했다.

## 생성·replay와 Tx

1. owner/path ID는 canonical positive int64 decimal로 해석한다. key/이름/MVP 조합을 검사하고
   필수 AuthorizeOwner 함수를 매 요청 호출한다. 이 함수는 business Tx 밖에서 실행되며 기본 허용 구현은 없다.
2. 첫 짧은 Tx에서 기존 namespace mapping을 잠금 조회하고 현재 parent owner/ACTIVE/tombstone을 확인한다.
   zone은 parent Guard 뒤에 확인한다. 기존 mapping이면 fingerprint와 현재 Book을 검증하고 replay한다.
3. miss는 최종 권위가 아니다. durable ID 발급·metadata 시각 선택 뒤, 별도 최종 Tx에서 Claim을 다시 수행한다.
   empty-key unique 직렬화가 parent lock보다 먼저다. Claim은 잠정 쓰기이며 Guard 실패 시 함께 rollback한다.
4. 현재 parent를 다시 로드한 뒤 신규 Book.New/Insert/완료 mapping을 같은 실제 Tx에서 수행한다.
   경쟁자가 먼저 commit했으면 현재 parent를 확인한 뒤 기존 identity를 사용한다. 사용하지 않은 ID는 재사용하지 않는다.
5. Store.Insert도 parent를 다시 잠그고 현재 상태를 확인한다. stale Domain 객체나 FK만으로 삽입을 허용하지 않는다.
   RETURNING의 snapshot을 Restore해 Result를 만든 뒤 commit 성공 후 반환한다.

Core와 같은 ACTIVE parent/Book 기준을 적용한다. Account 생성의 ARCHIVED replay를 Book에 확대하지 않았다.
parent Guard는 payload 비교보다 먼저다. 그 뒤 fingerprint 불일치는 Core처럼 conflict이며, 일치한 mapping에
대해 Book owner/account/venue·불변 timezone과 현재 삭제 상태를 검증한다. mutable displayName은 현재 값을 반환한다.
NULL/0/음수/foreign/없는 target·다른 parent/zone의 mapping은 새 생성으로 복구하지 않는다.

Book.createdAt을 parent.createdAt과 비교하거나 clamp하지 않는다. zero/범위 밖 시각 및 자신의
updatedAt < createdAt은 계속 거절한다. 기존 저장 시각·Compute/hash 입력을 정규화하지 않는다.
displayName은 Core 내부 Result처럼 반환하지만 새 public 응답 필드를 채택한 것은 아니다.

## 실제 검증

Windows의 기존 Go 1.27.3·CGO_ENABLED=0, `TRADING_REVIEW_REQUIRE_DB=1` 환경에서 실행했다.
test support가 loopback/refinvest_integration을 실제 확인하고 고유 schema만 생성·정리했다.
기존 Account/Book fixture·V1 형태 mapping과 Snowflake fixture를 사용했다. Member/권위 성공 함수는 명시적
테스트 대역이며 실제 issuer·위임/철회·Member 상태 선형화의 증거가 아니다.

| 검사 | 결과 |
|---|---|
| `go test -json -count=1 -timeout=3m ./internal/modules/tradingrecord/...` | 기존 포함 pass event 180개, 실패 0·skip 0. 신규 16 root group·54 subcase(70 pass event) |
| 변경 파일 gofmt / module | 포맷 통과. LF copy `go mod tidy -diff -modfile=...` 차이 없음, 원 go.mod/go.sum 보존 |
| `go build ./cmd/...` / `go vet ./...` | 통과 |
| `go test -count=1 -timeout=90s ./internal/architecture ./internal/platform/database ./internal/platform/identity ./internal/bootstrap` | 필수 PostgreSQL 상태로 통과 |
| 정적 보존 | 기존 Account Application/Store/contract 원문 및 IANA 목록 보존 확인 |

숫자는 root/subtest 실행 이벤트 수다. local race는 실행하지 않았으며 Linux/PostgreSQL/race CI는 exact PR head로 별도 확인한다.

- [Domain 회귀](../internal/modules/tradingrecord/internal/domain/book/book_test.go): parent가 child metadata보다 늦어도 허용, 자기 시각·상태 불변식과 기존 복원/UUID 복사 검증 유지.
- [Application](../internal/modules/tradingrecord/internal/application/book/create_test.go): source-derived 고정 fingerprint·입력/권위·상태/관계·race loser·commit 실패/UNKNOWN의 성공 Result 억제.
- [module/저장](../internal/modules/tradingrecord/tests/integration/bookcreate/storage_test.go): 실제 durable Snowflake와 모듈 조립, 정상 replay 무발급, 저장/재조회 시각 일치, parent 거절·잘못된 mapping·namespace·최종 parent 재검증.
- 같은 파일의 실패 주입: claim/Insert/완료 전후 4개 지점 × 오류/취소/panic 3종 전체 rollback·원 key 재접수, 완료 0건, FK commit 실패/unique SQLSTATE, missing/closed/foreign/nested Scope.
- [경합](../internal/modules/tradingrecord/tests/integration/bookcreate/concurrency_test.go): 동일 key의 같은 입력/다른 name·zone·parent, 삭제 선행 차단, 생성 선행 뒤 삭제 inventory 포함. backend PID·pg_blocking_pids와 gate로 실제 대기를 관측하고 시작한 goroutine을 join했다.

## 미실행·남은 조건

현재 parent row lock과 SQL 삭제 fixture는 일부 경로의 검증이다. 실제 DeletionRequest/count/checklist·
root-independent carrier·Member/late create·모든 writer/FK/trigger graph를 구현/검증한 것은 아니다.
zone/Unicode의 Core·Go·최초 ingress 차이와 T05 전체 wire/precision 정책은 여전히 별도다.
실제 Core→Go HTTP·정상 서비스 인증/위임·현재 Member 권위·공개 오류/nullable/trace·E2E는 미실행이다.
commit 응답 유실/복구 budget, 기존 DB history·migration/restore·node registry/seed·Core TR writer 중단과
운영 인계·부하/EXPLAIN은 완료하지 않았다. 테스트 DDL을 production migration으로 사용하지 않는다.
ADR-074/075 전체·재처리 receipt/retention/profile을 이번 기능에 자동 채택하지 않는다.
