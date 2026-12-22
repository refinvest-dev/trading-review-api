# Application·Port·Adapter·실행 조립 예제

아래는 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)을 적용하는 설명용 단편이다.
명시한 예외를 제외하고 타입/필수 필드를 생략한 pseudocode이며 실행 가능한 production API가 아니다.
기존 실제 구현은 마지막 링크에서 확인한다. context의 미채택 auth/ACK 계약이나 DB baseline을 승격하지 않는다.

## Inbound와 Outbound Port

```go
// port/inbound/book: package book
type CreateCommand struct {
    ActorID string // verified inbound actor only; not a body ownerId
    AccountID string
    DisplayName string
    // Actual Book creation also needs approved product/mode/settlement/timezone,
    // idempotency input and the exact contract fields. This is a shape example.
}
type Created struct { ID string }
type CreateFunc func(context.Context, CreateCommand) (Created, error)

// port/outbound/persistence: package persistence
type BookCreator interface {
    Insert(context.Context, *book.Book) error
}
type BookStore interface {
    LoadByID(context.Context, ident.OwnerID, ident.BookID) (*book.Book, error)
    Update(context.Context, *book.Book, int64 /* expectedVersion */) (
        newVersion int64, err error,
    )
}
type CreateGuard interface {
    RequireCreateBook(context.Context, ident.OwnerID, ident.AccountID) error
}
type CreateTx func(context.Context,
    func(context.Context, CreateGuard, BookCreator) error,
) error
```

변경용은 Store, 조회용은 Reader로 구분한다. LoadByID/Insert/Update를 모두 모든 소비자에게 강제하지
않는다. Create만 소비하면 Insert만 있는 작은 능력을 받고 LoadByID/Update가 필요한 소비자는 좁게 정의한다.
[23번](../23-reader-store-contracts.md)이 projection 조회와 command 복원·저장 메서드 기준을 정의한다.
일반 query는 Reader projection, command의 불변식 복원은 Store, 여러 저장 요소의 발행은 PublicationStore로
구분한다. 필요한 것만 구현하며 이 표를 거대한 Store 생성 지시로 해석하지 않는다.

private validate는 domain, Command 필수 값/ID 해석은 application, JSON 타입/크기는 HTTP adapter가 담당한다.
같은 입력을 각 계층이 다른 의미로 검증할 수 있다. HTTP schema validation이 Domain 불변식을 대체하지 않는다.

## Application: 생성과 Tx 결과

```go
// application/book: constructor creates a service; it does not create/persist a Book.
type CreateService struct {
    tx persistence.CreateTx
    nextID func(context.Context) (domainbook.ID, error)
    now func() time.Time
}

func NewCreateService(tx persistence.CreateTx,
    nextID func(context.Context) (domainbook.ID, error),
    now func() time.Time,
) (*CreateService, error) {
    if tx == nil || nextID == nil || now == nil { return nil, ErrConfiguration }
    return &CreateService{tx:tx, nextID:nextID, now:now}, nil
}

// Processing shape, not a complete CreateTradingBook implementation:
// actor/IDs/name/contract validation -> stable ID/time and admission intent
// -> tx(callback) -> current Guard -> durable idempotency replay/reservation
// -> domainbook.New(...) -> Insert -> durable response/outbox if required -> return nil
// -> known commit -> map Created; any error/UNKNOWN -> zero Result and recovery path.
```

constructor는 nil function을 확인하고 composition은 typed nil concrete 의존성을 전달하지 않는다.
Execute/Create는 ctx를 첫 인자로 받는다. Command의 actor를 임의 문자열로 만들 수 있어도 인증 증명이
되지는 않는다. verified inbound 또는 승인된 Worker 경계만 호출하며 read도 owner/parent/Guard를 확인한다.

ID/시각은 callback 밖에서 고정하거나 DB-only retry에서 같은 의미를 보존하도록 pin한다. 저장해야 하는
defaults/VersionSet/Generation/hash는 실제 durable admission 계약에서 정한다. 위 Create 단편을 그대로
HTTP에 mount하지 않는다. 메모리 map으로 idempotency를 대체하지 않는다. Compute/Storage I/O는 Tx 밖에서
수행하고 완료 후 fresh Tx에서 다시 검증한다.

callback 안에서 Result를 변수에 넣어도 Runner가 성공하기 전에는 반환하지 않는다. Record 성공/Analysis
실패는 같은 실제 Tx에서 rollback한다. commit UNKNOWN에서 Created를 반환하거나 새 ID로 blind retry하지 않는다.

## PostgreSQL: Row·Mapper·Store

```go
// adapter/outbound/postgres/book: private persistence model; shape example.
type bookRow struct {
    ID, AccountID int64
    DisplayName string
    CreatedAt time.Time
    Version int64
}

func (r bookRow) restore() (*domainbook.Book, error) {
    return domainbook.Restore(domainbook.Snapshot{
        ID:domainbook.ID(r.ID), AccountID:domainbook.AccountID(r.AccountID),
        Name:r.DisplayName, CreatedAt:r.CreatedAt, Version:r.Version,
    })
}

// Insert/Update obtains b.Snapshot() first; conversion performs no query or defaults.
// The bound Scope then runs SQL against this module's tables in the same Tx.
// UPDATE ... WHERE id=$id AND version=$expected; check RowsAffected/RETURNING.
// newVersion is provisional until the enclosing Runner confirms commit.
```

row↔domain 변환은 순수하게 수행한다. mapper가 pool에서 parent를 조회하거나 ID/시각을 생성하지 않는다.
실제 Book은 전체 필드·nullable/enum/version·parent 정합성과 조회 범위를 정의한다. DB의 잘못된 상태를
사용자의 400 입력 오류로 반환하지 않고 context에 따른 안전한 unavailable/internal 분류로 처리한다.

Store는 nil/closed/foreign Scope와 Tx 누락을 거절하며 Pool로 fallback하지 않는다. CAS의 0건은 정의한
conflict로 처리한다. 부재/타 사용자 여부를 누구에게 공개하는지는 owner-filtered query와 계약에 따른다.
driver error를 그대로 HTTP에 wrap하지 않는다. resource Close/rows.Err와 대형 결과의 bounded mapping도 담당한다.

## HTTP: Decode·Actor·Use Case·Response

```go
// adapter/inbound/http/book: pseudocode, using the actual inbound model.
type Handler struct { create inbound.CreateFunc /* + decoder/auth/error writer */ }

func (h *Handler) createBook(w http.ResponseWriter, r *http.Request) {
    actor, err := h.verifyActor(r) // service + delegation + authority; draft gate remains
    if err != nil { h.writeError(w, r, err); return }
    req, err := h.decodeBounded(r) // schema/size/exact field/duplicate/extra JSON policy
    if err != nil { h.writeError(w, r, err); return }
    result, err := h.create(r.Context(), inbound.CreateCommand{
        ActorID:actor.Subject, AccountID:req.AccountID, DisplayName:req.DisplayName,
    })
    if err != nil { h.writeError(w, r, err); return }
    h.writeCreated(w, r, mapCreatedResponse(result))
}
```

decoder/auth/error helper는 설명을 위한 생략이며 현재 Handler 구현이 아니다. Content-Length뿐 아니라
실제 bytes에도 상한을 적용하고 JSON Decoder의 case-insensitive matching/duplicate 허용을 계약에 맞춰
보완한다. body ownerId를 actor로 전달하지 않고 인증 전 path 정보를 metadata 공개 근거로 사용하지 않는다.
중복 header·error/trace/no-store는 승인된 wire에 맞춘다. GET에 Create용 idempotency row를 일괄 생성하지 않는다.

HTTP request/response는 tag가 붙은 wire DTO다. Domain/Snapshot/SQL row를 직접 marshal하지 않는다.
성공 code/schema/error envelope는 context 정본에서 확정한 값을 사용한다. 내부 401/403의 public mapping도
proxy 계약에 따른다. 공통 error writer는 기술 JSON 출력을 재사용하고 각 domain 오류 의미는 adapter가 분류한다.

## Worker·Compute·Storage

```text
Run(ctx): bounded lifecycle + join
  Tick: short claim Tx commits owner/attempt/lease
    -> Compute/Storage external I/O outside Tx
    -> fresh bound Tx: owner/Guard/generation/lease/pin recheck
    -> module-owned staging/publication/disposition/ACK outbox
  shutdown: stop admission/claim -> cancel/drain -> join -> shared clients/pool close
```

lease/CAS와 Dispatch 상태는 업무 port/application이 소유한다. generic BaseWorker나 timer가 임의 변경하지
않는다. Compute adapter는 transport status를 업무 의미로 변환하며 timeout을 즉시 terminal failure로
바꾸지 않는다. accepted long job은 HTTP request Context와 수명을 분리한다. body/stream Close·크기/메모리
제한·partial output cleanup을 명시한다. ACK는 commit 후 dispatcher가 같은 ackId/payload로 전송·재전송한다.

## Module·Bootstrap·Config

```go
// Composition bridge shape; Scope never enters application port DTOs.
createTx := func(ctx context.Context,
    fn func(context.Context, persistence.CreateGuard, persistence.BookCreator) error,
) error {
    return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
        bound := records.BindForCreate(scope) // proposed composition API, not implemented
        return fn(ctx, bound.Guard, bound.Books)
    })
}
```

module.go는 내부 concrete를 조립하고 bootstrap은 공개 composition API와 platform만 다룬다.
New/Bind 호출이 권한 검증은 아니다. capability를 callback 밖에 보관하지 않는다. 다른 module root를
application에 넘기지 않고 필요한 business contract만 전달한다. HTTP/Worker는 같은 Use Case 규약을 공유한다.

환경변수/.env 읽기는 config/bootstrap에서 완료하고 역할별 검증된 값만 전달한다. 현 runtime은 process
환경변수만 읽으며 .env 파일 생성만으로 자동 load하지 않는다. secret/URL을 오류에 출력하지 않는다.
logger/clock/client를 모두 하나의 Deps에 넣어 각 Use Case에 넘기는 service locator는 피한다. 의존성마다
소유자/Close 책임을 정하고 constructor 실패 시에도 이미 연 자원을 누출하지 않는다.

## 실제 동작하는 참조

- [Account 단건](../../../internal/modules/tradingrecord/ownerread/internal/application/account/get.go)·[Book 단건](../../../internal/modules/tradingrecord/ownerread/internal/application/book/get.go): 입력 ID·owner/parent/Guard projection과 작은 Reader.
- [PostgreSQL reader](../../../internal/modules/tradingrecord/ownerread/internal/adapter/postgres/reader.go): typed row와 READ COMMITTED 단일 statement.
- [module.go](../../../internal/modules/tradingrecord/module.go): 현재 New/Bind. 위 BindForCreate는 아직 없다.
- [bootstrap bridge](../../../internal/bootstrap/ownerqueries.go): callback 결과를 Runner 성공 후 반환하는 실제 예.
- [database Runner](../../../internal/platform/database/runner.go): Scope 수명·cleanup·UNKNOWN 분류.
- [HTTP runtime](../../../internal/platform/httpserver/server.go): 실제 drain/join. business HTTP adapter는 아니다.

이 코드들이 완전한 Create/Worker/Outbox API를 구현한 것으로 취급하지 않는다. 기존 persistence path는
[22번](../22-package-organization.md#현재-코드와-적용-범위)의 정리 대상으로 보존했다.

## 오류·version·값의 연결

요청 이름으로 New가 실패한 경우와 DB row로 Restore가 실패한 경우는 [24번](../24-error-contracts.md)의
발생 경로로 구분한다. 원 Domain 오류 문자열을 HTTP message로 복사하지 않는다. Update의 no-op/0건/
newVersion·retry와 client version gate는 [23번](../23-reader-store-contracts.md)을 따른다.
시간/NULL/부분 수정의 세 상태는 [25번](../25-time-values-null.md)의 Mapper/DTO 경계에서 처리한다.
실제 구현 여부와 예제 상태는 [현재 상태](../../../engineering/IMPLEMENTATION_STATUS.md)를 확인한다.
