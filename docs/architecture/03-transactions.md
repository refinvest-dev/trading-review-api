# 트랜잭션 설계 — 방식 미확정

## 고정 요구사항
동일 DB의 Record/Analysis 변경은 동일 실제 Tx에서 전부 Commit 또는 Rollback한다.
교차 Workflow가 원자적 경계를 결정하고 모듈 참여 메서드는 별도 Commit하지 않는다.
외부 Compute/Storage I/O는 Tx 밖에서 한다. 원자적 저장의 Tx 누락은 오류이며 Pool fallback 금지.
종료 scope 재사용과 전파된 Context의 중첩 Tx는 오류로 거절한다. callback 내 비동기 goroutine
DB 접근은 금지한다. Go가 goroutine identity나 임의의 새 Context의 중첩을 자동 검사하지는 않는다.
오류/취소/panic에서 rollback·자원 정리를 시도하고 원래 원인을 보존한다.
취소된 요청 Context 때문에 cleanup 자체가 무력화되지 않도록 제한된 cleanup context를 검토한다.
Commit 응답 유실은 업무 실패로 단정하지 않고 멱등 키/영속 상태 재조회로 복구한다.

## 대안
| 후보 | 장점 | 주의점 |
|---|---|---|
| WithinTx(ctx, callback), Context scope | 작은 구조적 인터페이스, 모듈 간 전달 쉬움 | 암묵적 Tx, scope 유출, runtime 누락 검사 |
| 명시적 opaque Tx scope | 참여 여부가 시그니처에 보임 | 여러 port로 전달, 공용 기술 타입 의존 |
| Tx-bound Unit of Work/Store 제공 | Tx 없는 Store 호출을 줄임 | 모듈별 Store 조립 복잡, 거대 UoW 위험 |

아직 어느 방식도 채택하지 않았다. pgx.Tx를 domain/application contract에 노출하는 방식은 피한다.
pgx.Tx는 인터페이스다. platform/database가 실제 pool/tx 생성·해석·종료를 소유한다.
읽기 전용 Pool 조회와 Tx 필수 저장의 API를 구분한다. scope가 다른 pool/DB에서 만들어졌으면 거절한다.

## 결정 gate
최소 두 모듈의 작은 실제 PostgreSQL spike로 대안을 평가한다. 실제 업무 패키지를 미리 채우지 않는다.
Record 성공 후 Analysis 실패 → 전부 rollback, 성공 → 함께 commit, Tx 없음/중첩/종료 후 재사용,
callback 오류/취소/panic, 다른 DB scope, commit 불명확성 복구를 검증한다.
선택 이유와 scope 수명·오류 계약을 로컬 구현 ADR에 기록한 후 production abstraction을 만든다.
공유 원자성/제품 상태 계약이 바뀌는 결정은 context ADR로 승격한다.

## DB 잠금
Account/Book/Raw scope를 함께 다루는 잠금 계층과 같은 레벨의 정렬 기준을 SQL 설계에서 확정한다.
모든 접수/발행/삭제/권한 발급 write가 참여해야 한다. READ COMMITTED에서 단순 COUNT 후 INSERT는
요청 시점 checklist를 고정하지 못한다. 같은 Guard로 대상 변경을 직렬화하고 count와 대상 목록을
같은 Tx에 저장하는 방식을 검증한다. 정확한 SQL·lock mode는 미확정이며 추측해 구현하지 않는다.

## Go 적용 시 확인

Context에 Tx를 넣는 방식은 편의상 기본 선택으로 삼지 않는다. Context를 optional dependency
전달에 사용하지 말라는 표준 지침을 고려해 명시 scope/UoW와 비교하고 선택 이유를 남긴다.
scope가 Context에 있어도 Tx 자체의 병렬 안전성을 뜻하지 않는다. 동일 callback goroutine에서
DB 작업을 순서대로 수행하며 cleanup·panic·취소 계약은 [Go 설계](11-go-design.md)를 따른다.
Tx 오류가 retryable이어도 외부 I/O가 포함된 전체 Use Case를 무조건 재실행하지 않는다.
DB-only 재시도와 Commit 결과 불명확 재조회를 구분한다.

## 3단계 비교 결과와 실험 순서

현재 선택: 미확정. 먼저 명시 scope 또는 Tx-bound capability를 실험하고 Context 방식과 비교한다.
기존 Spring의 thread-bound Tx를 그대로 이식하는 것을 선택 근거로 삼지 않는다.

| 후보 | 모듈 경계 문제 | 빠지면 안 되는 검증 |
|---|---|---|
| Context scope | 필수 의존이 숨겨짐, 종료 Context 재사용 | private key·adapter 전용 접근·Tx 없음 오류·동일 pool |
| 명시 opaque scope | 공통 타입 위치/제조 권한/가짜 scope | pgx 비노출·잘못된 DB/scope 거절·수명/close |
| Tx-bound module capability | scope마다 모듈별 facade/store 묶음 필요 | closure 유출/종료 후 호출 거절·실제 같은 Tx |

명시 scope의 type을 platform에 두면 contract→platform 금지 규칙과 충돌한다. scope는 public
business DTO가 아니라 기술 실행 계약이므로 별도의 작은 기술 패키지와 예외를 명시하거나,
Tx-bound capability로 business contract에서 제거하는 대안을 비교한다. 아직 예외를 승인하지 않았다.
서로 다른 package가 각자 정의한 이름 타입은 같은 구조라도 자동으로 같은 Tx scope가 되지 않는다.
unexported marker 메서드를 쓰면 타 package의 구현을 막으므로 factory/검증 위치까지 설계한다.

### 실험 fixture 요구

실제 Aggregate 대신 두 개의 작은 모듈과 test table을 사용해 최소 두 대안을 같은 시나리오로 비교한다.
Go module/toolchain과 PostgreSQL 실행 환경을 준비한 뒤 integration 전용 DB에 한정한다.

| 실험 | 기대 |
|---|---|
| A 저장 후 B 실패 | 양쪽 rollback, outbox/idempotency도 rollback |
| 성공 | 두 변경이 같은 DB Tx identity에서 commit |
| Tx 없음/종료 scope/다른 pool·DB/중첩 | 실패, Pool fallback/별도 commit 없음 |
| callback 오류/취소/panic | 제한된 rollback 시도·자원 반환·원인 전파 |
| 취소와 commit 경합/commit 응답 유실 | UNKNOWN 구분, 동일 key 상태 재조회로 복구 |
| capability callback 밖 보관·재사용 | 종료 scope 오류 |
| DB-only deadlock/serialization retry | 새 Tx에서 전체 DB 단위 재시도, 외부 I/O 반복 없음 |

pgxpool BeginTx의 context는 begin 동작에 영향을 주며 취소만으로 자동 rollback되지 않는다.
cleanup 책임을 Runner에 둔다. pgx의 nested Begin은 savepoint일 수 있어 서비스의 중첩 거부
규칙과 혼동하지 않는다. 정확한 버전 선택 후 동작을 검사한다.
[pgxpool BeginTx](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Pool.BeginTx)

[첫 PostgreSQL spike](../../engineering/TRANSACTION_SPIKE.md)에서 명시 scope와 Tx-bound
capability의 공통 정합성·수명을 검사했다. 같은 Runner를 공유한 호출부 비교이며 Context Tx
lookup 방식의 구현/비교나 production 방식 최종 채택은 아니다. capability를 우선 구체화하되
실제 모듈 binding과 장애 검증·선택 ADR은 남아 있다. WithinTx를 최종 권장안으로 승격하지 않았다.
잠금과 publication은 [Guard 설계](13-locking-publication.md), 저장 원자성은
[persistence 경계](12-persistence-boundaries.md)를 함께 검증해야 한다.

## Tx 경계와 복구 책임 재검토

어떤 오류도 UNKNOWN으로 일괄 처리하지 않는다. callback 오류·서버가 명시한 rollback/constraint
실패와 commit 응답 유실 같은 결과 불명확성을 구분한다. rollback 실패는 원래 원인과 함께
관측하고 실패한 connection을 정상 pool 자원으로 재사용하지 않도록 실제 driver cleanup을 확인한다.
무조건 재시도 대신 key·영속 상태로 판단한다. Tx-bound capability를 callback 밖에 저장할 수
없는 것은 Go type system만으로 보장되지 않으므로 scope 수명 검사를 실제로 구현/검증한다.

## 모듈 경계 후속 증거

[모듈·Guard spike](../../engineering/SCOPE_GUARD_SPIKE.md)에서 모듈 root가 같은 Tx scope로
Store/Application을 binding하고 Workflow가 공개 contract만 소비하는 형태를 컴파일·DB 검증했다.
[조립 후보](14-transaction-bound-composition.md)를 우선 구체화하되 실제 production facade와
네트워크/rollback 장애·재시도·선택 ADR은 남아 있다. fixture의 성공만으로 G01을 닫지 않는다.
