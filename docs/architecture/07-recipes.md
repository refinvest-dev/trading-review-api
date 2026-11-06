# 설명용 Go 구현 예제

아래는 구조 설명용 스니펫이다. 현재 실행 가능한 코드나 확정 wire/Tx API가 아니다. 단편은 서로 다른 package에 속하며 생략된 타입/필드가 있다.
실제 구현 후 테스트되는 코드 링크로 대체한다. 각 파일은 자기 모듈의 중첩 internal 안에 둔다.

## Domain: 생성과 복원, 전이를 분리
```go
type BookID string
type OwnerID string
type Book struct { id BookID; owner OwnerID; blocked bool }
func NewBook(id BookID, owner OwnerID) (*Book, error) {
    if id == "" || owner == "" { return nil, ErrInvalidIdentity }
    return &Book{id: id, owner: owner}, nil
}
func (b *Book) CheckOwner(owner OwnerID) error {
    if b == nil || b.id == "" || b.owner == "" { return ErrInvalidState }
    if b.owner != owner { return ErrNotFound }
    return nil
}
// Restore validates persisted invariants but emits no creation event.
// Deletion generation and transition methods follow the Context state machine.
```
ID 변환/validation은 adapter와 application 경계에서 수행한다. 예제 owner 검사 하나가
DB Scope Guard를 대체하지 않는다. 공개 setter로 lifecycle 상태를 임의 변경하지 않는다. Book{}도 만들 수 있으므로
zero value/복사/저장 검증 규칙은 Go 설계를 따른다. 다른 공개 전이도 무효 상태를 거절해야 한다.

## Port와 Application
```go
// port/inbound: command/result are not HTTP DTOs.
type CreateBookCommand struct { ActorID string; AccountID string }
type CreateBookResult struct { BookID string }
// 실제 interface 소비자가 있을 때만 선언한다. 함수 주입 대안도 아래 참조.
type CreateBook interface {
    Execute(context.Context, CreateBookCommand) (CreateBookResult, error)
}

// port/outbound: consumer-owned capability, no pgx/sql/HTTP.
type BookStore interface {
    Save(context.Context, *book.Book) error
}
```
Application 처리 순서: 검증된 actor → Account 권한/Guard → Tx 안 재검증 → Aggregate 생성 →
Store 저장 → commit → Result. Tx 전달의 실제 시그니처는 transactions 결정 뒤 확정한다.
Save가 atomic 저장인데 Tx가 없으면 오류를 반환해야 한다.
DB read 모델을 domain으로 복원할 때 불변식 검증을 생략하지 않는다.

## HTTP adapter
```go
func (h *Handler) CreateBook(w http.ResponseWriter, r *http.Request) {
    principal, ok := h.auth.Principal(r.Context())
    if !ok { h.errors.Unauthenticated(w, r); return }
    req, err := h.decodeBounded(r) // size, syntax, required fields
    if err != nil { h.errors.Write(w, r, err); return }
    result, err := h.create.Execute(r.Context(), inbound.CreateBookCommand{
        ActorID: principal.Subject, AccountID: req.AccountID,
    })
    if err != nil { h.errors.Write(w, r, err); return }
    h.respond(w, r, result) // maps result to contract response
}
```
handler에 DB/Compute client를 주입하지 않는다. idempotency 처리는 HTTP 메모리가 아닌
application의 durable 접수 경계에 연결한다. body ownerId는 전달하지 않는다.

## module.go와 bootstrap
```go
// package tradingrecord: composition API; not a business contract.
type Module struct { /* unexported internal adapters and facades */ }
func (m *Module) HTTPHandler() http.Handler { return m.httpHandler }
func (m *Module) RevisionReader() revision.Reader { return m.revisions }
// 실제 구현에서는 소비자별 Guard/Pointer/Deletion/Reprocessing 능력을 각각 반환한다.
// 단일 lifecycle.Service 타입은 정의하지 않는다.
func (m *Module) RunWorkers(ctx context.Context) error { return m.workers.Run(ctx) }

// bootstrap (pseudocode: dependency structs finalized when implemented)
records := tradingrecord.New(recordDeps)
// 아래 호출 이름은 조립 순서 설명용이며 아직 확정된 Go API가 아니다.
analyses := analysis.New(analysisDeps, recordCapabilities)
flows := workflow.New(workflowDeps, recordLifecycleCapabilities, analysisLifecycleCapabilities)
```
공개 constructor 인자에 외부에서 이름을 붙일 수 없는 중첩 internal 타입을 요구하지 않는다.
DB pool 같은 기술 인자는 composition 경계에서만 허용한다. 업무 contract로 넘기지 않는다.
처음부터 실제 소비자가 필요한 작은 capability를 주입하며 존재하지 않는 통합 Lifecycle 타입을 선제 생성하지 않는다.
HTTP 경로 등록 충돌은 bootstrap 검증 대상으로 둔다. Worker 구동은 API 프로세스에서 자동 시작하지 않는다.

## 오류 변환
Domain 오류 → Application 업무 오류 → HTTP 계약 code/status.
DB unique violation → idempotency replay/conflict 등 명시된 업무 의미.
Compute transport timeout → unknown/retry 판단, 즉시 업무 terminal failure로 치환하지 않음.
오류에 원본 거래 payload/token/SQL 전체를 넣지 않는다.

2단계의 공개 표면/직접 주입/adapter 선택 기준은 [공개 계약](02-domain-contracts.md),
생성과 종료 책임은 [조립 문서](09-composition.md)를 따른다. Tx 적용 예제는 3단계 결정 후 작성한다.

## 단일 Use Case의 함수 주입 대안

```go
// handler package: Command/Result는 inbound package의 모델을 사용한다.
type createBookFunc func(context.Context, inbound.CreateBookCommand) (inbound.CreateBookResult, error)
// module.go는 concrete service.Execute를 handler 생성자에 전달한다.
// handler는 application 구현 package를 import하지 않는다.
```

함수 주입·작은 인터페이스 중 실제 소비자에 맞는 하나를 선택한다. *Interface를 넘기거나
서비스 메서드를 모두 복제한 interface를 선제 생성하지 않는다. [Go 설계](11-go-design.md)의
typed nil·오류·context·자원 ownership 규칙을 실제 예제 구현과 함께 검증한다.
