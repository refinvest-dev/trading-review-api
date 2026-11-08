# Use Case 입출력과 API DTO 경계 검토안

상태: **설계 검토안**. Command/Query→Result와 API Request/Response 분리를 채택 방향으로 제안한다.
실제 타입/endpoint·Domain·DB 변경을 승인하거나 구현한 문서가 아니다. 제품 정본은 context다.
먼저 [설계 재검토 목록](../../engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)의 범위를 확정한다.

## 호출 형태

Go Use Case의 기본 형태는 `Execute(ctx, Command/Query) (Result, error)`다.
ctx는 첫 인자로 두고 cancellation/deadline/trace 수명을 전달한다. 업무 입력과 의존성·DB Tx를 Context로 숨기지 않는다.
Command/Query/Result는 작은 값 struct를 기본으로 한다. 포인터·optional·stream은 실제 의미가 있을 때만 쓴다.

```text
HTTP JSON/path/query/header
  → API Request DTO + 인증된 호출 정보
  → Command / Query
  → Application Use Case
  → Result 또는 error
  → API Response DTO 또는 ErrorResponse + HTTP status/header
```

Command는 상태 변경 의도, Query는 조회 의도다. command 수행 중 Aggregate를 SELECT하는 것은 자연스럽고
command-side Store의 책임이다. Query가 실행 상태를 바꾸거나 Compute 작업을 접수하게 만들지 않는다.
이 구분은 message bus·event sourcing·별도 read DB를 요구하지 않는다.

## 타입별 역할

| 타입 | 담는 내용 | 제외하는 내용 |
|---|---|---|
| API Request | 해당 wire의 body/path/query/header 값과 JSON/validation 규칙 | client가 정하는 owner·DB row·Aggregate |
| Command/Query | Use Case가 필요한 업무 입력과 검증된 주체에서 얻은 scope, command의 멱등성 정보 | http.Request/ResponseWriter·cookie·raw JWT·pgx.Tx |
| Result | 성공한 작업의 의미·값/projection·필요한 admission/replay 정보 | HTTP status·header·공개 문구·raw driver error·mutable Aggregate |
| API Response | 해당 API 계약의 JSON shape·문자열 ID·nullable/page·직렬화 시각 | Domain Snapshot·JPA/pgx model의 직접 직렬화 |
| error | errors.Is/As로 판별하는 작업 실패 의미 | 오류를 품은 정상 Result·secret/raw 원인 |

아래는 **형태 설명용**이며 실제 package/type/actor/field 확정은 Use Case 카드에서 한다.

```go
type CreateAccountCommand struct {
    OwnerID        string // 검증된 actor에서 공급; API body의 ownerId가 아님
    IdempotencyKey string // HTTP에서는 header에서 변환
    Venue          string
    DisplayName    string
}

type GetAccountQuery struct {
    OwnerID   string
    AccountID string
}

type CreateAccountResult struct { Account AccountView }
type GetAccountResult struct { Account AccountView }

type CreateAccountFunc func(context.Context, CreateAccountCommand) (CreateAccountResult, error)
type GetAccountFunc func(context.Context, GetAccountQuery) (GetAccountResult, error)
```

context import와 AccountView 정의는 생략했다. 타입 이름을 맞추기 위한 빈 interface/base class를 만들지 않는다.
interface가 필요하면 실제 소비자 메서드만 정의하며 단일 함수 주입도 허용한다. 공통 Command/Query interface,
BaseUseCase·handler bus·generic Result[T]·공통 success/error envelope는 기본 규칙으로 도입하지 않는다.

## 구조가 같을 때의 재사용

API req/res와 Use Case 입출력은 의미/소유권이 다르므로 명시적으로 변환한다. 처음 필드가 같아도 wire의
omitempty/nullable·인증 header·pagination 변경이 Application에 자동 전파되게 alias하지 않는다.
Result의 동일한 조회 값은 AccountView/BookView처럼 재사용할 수 있고, 의미 없는 Result wrapper를 매번 강제하지 않는다.
생성/조회/목록의 값과 의미가 다르면 작업별 Result를 분리한다. replay flag도 실제 소비자가 필요할 때만 둔다.

입출력은 기본적으로 `internal/port/inbound/<기능>/<usecase>`가 소유하고 Application과 inbound adapter가 소비한다.
다른 모듈/외부 조립부가 필요한 공개 능력은 `contract`에 둔다. 공개 contract DTO가 동일한 inbound 의미를 이미
제공한다면 직접 사용하고 internal DTO·변환 adapter를 중복 생성하지 않는다. 모든 HTTP Use Case를 모듈 공개
contract로 만드는 것도 요구하지 않는다. 기존 ownerquery는 bootstrap 소비자가 있는 실제 public contract 사례다.
어느 표면을 사용할지는 실제 caller·조립 방식과 함께 확정하며 contract가 nested Domain/SDK를 import하지 않게 한다.

## API 변환과 신뢰 경계

브라우저→Core public API, Core/Gateway→Go internal API, Go 모듈 간 contract는 서로 다른 경계다.
현재 public req/res는 context OpenAPI가 기준이며 Core→Go의 신규 command wire를 public DTO와 같다고 추정하지 않는다.
ADR-074는 두 GET·위임/authority의 DRAFT다. 새 내부 create/delete 경로는 context에서 먼저 설계한다.

- body/path/query/header parsing·크기/unknown field·기본 wire 형식은 HTTP adapter에서 처리한다.
- owner는 검증된 actor에서 공급한다. Command에 OwnerID가 있다는 사실이나 exported Actor struct만으로 인증을 증명하지 않는다.
- Application은 현재 소유권·parent·삭제 Guard·상태·멱등성·작업 순서·Tx를 확인한다.
- Domain은 순수 불변식·상태 전이를 검사한다. HTTP 이외 입력도 같은 불변식을 거쳐야 한다.
- idempotency operationId/의미 payload는 기존 계약을 보존한다. HTTP body raw bytes나 Go 메서드 이름에서 새 hash/namespace를 만들지 않는다.
- Result는 command commit 성공 뒤에만 반환한다. UNKNOWN/cleanup 실패를 일반 validation/conflict로 덮지 않는다.
- error→정본 ErrorResponse/status/header 변환은 HTTP adapter 책임이다. err.Error()를 message로 내보내지 않는다.

Read DTO는 Aggregate가 아니며 Domain Snapshot은 DB 매핑용 값이다. 둘 다 현재 Guard나 장기 접근권한을 대신하지 않는다.
ID는 API에서 decimal string/기존 opaque ID 계약을 유지하고 내부에서 float64를 거치지 않는다.
NULL/미지정/빈 값, metadata microsecond 저장과 원본/hash 시각은 [25번](25-time-values-null.md)에 따라 구분한다.

## 짧은 요청과 장기 작업

Account/Book 생성은 현재 계약상 단기 command + 201이다. 결과와 멱등 mapping을 같은 Tx로 확정하는지 설계한다.
Import validation·Analysis·Reprocessing·삭제는 접수 결과와 실행 완료를 구분한다. 202 Result가 계산/purge 완료를 뜻하지 않는다.
브라우저 취소와 이미 접수된 durable 작업 취소는 별개다. cancel Use Case는 현재 지원하는 상태·멱등성·권한을 별도 정의한다.
Worker 입력은 승인된 Run/attempt/job identity에 맞추며 모든 Worker command에 HTTP Idempotency-Key를 강제하지 않는다.
큰 업로드/결과를 Command의 무제한 []byte나 Result 전체 배열로 전달하지 않는다. bounded stream/resource·Close/취소 소유권은
해당 Use Case에서 정한다. 이 문서가 스트리밍 API를 추가한 것은 아니다.

## 구현 전에 만드는 Use Case 카드

각 카드에는 목적/caller·Command/Query 필드 출처·Result·전제/상태 전이·권한/Guard·멱등성·성공/실패·Tx/잠금·
외부 I/O·timeout/cancel·API req/res 매핑·Acceptance ID를 포함한다. Domain 카드와 API 필드 표를 함께 리뷰한다.
확정한 범위에 대해서만 구현하며 Rename/Archive·client version·cursor·새 오류를 편의상 추가하지 않는다.
