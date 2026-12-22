# 조회용 Reader와 변경용 Store

상태: Go 내부 persistence 계약의 작성 기준. 기존 PostgreSQL·서비스/모듈 소유권·context 제품 계약을
유지한다. [저장 경계](12-persistence-boundaries.md), [작성 규칙](21-coding-conventions.md),
[package 기준](22-package-organization.md)을 구체화한다. 새 쓰기 API·DB version column·migration을
구현하거나 승인한 문서는 아니다.

## 분리 기준: SQL 종류보다 사용 목적

**조회용 Reader / 변경용 Store**로 나눈다. Store를 write-only라고 부르지 않는다. 변경을 위해
Aggregate를 로드하는 SELECT도 command-side Store의 책임이다.

| 구분 | Reader | Store |
|---|---|---|
| 소비 목적 | 상세·목록·검색 등 조회 결과 반환 | 생성·업무 전이·수정·원자적 저장 |
| 조회 결과 | 필요한 projection/View/Page·접근 정책용 snapshot | 불변식을 검증해 복원한 Aggregate |
| SQL | 조회, 필요하면 읽기 Tx | 변경을 위한 SELECT + INSERT/UPDATE·원자 capability |
| 변경 책임 | 업무 데이터·접수/lease/idempotency 상태를 변경하지 않음 | 검증한 변경·expected version·Guard 조건으로 저장 |
| 기본 이름 | BookReader | BookStore |

조회 projection도 owner·parent·공개 상태·현재 삭제 Guard를 확인한다. Reader는 무권한 조회 경로가
아니다. 현재 OwnerReader처럼 정책 판단에 필요한 Scope/parent와 View를 한 snapshot으로 반환할 수 있다.
이 값은 변경 가능한 Aggregate나 장기 권한 토큰이 아니다. Query가 일관성을 위해 짧은 DB Tx를 사용하는
것도 허용한다. read 전용이라는 이유로 pool fallback이나 snapshot 조건 생략을 허용하지 않는다.

Store의 Load는 **변경할 모델을 복원하는 command-side 조회**다. Reader의 화면 DTO를 New로 재조립해
command 불변식/Guard를 우회하지 않는다. read projection을 일부 참고하는 command라도 변경 근거는
현재 Store/Guard와 원자 조건으로 재확인한다. 일반 Reader 조회를 모두 FOR UPDATE로 바꾸지 않는다.

같은 DB·테이블·pool을 사용하면서 Port와 소비 책임을 나누는 설계다. 별도 read DB·replica·event sourcing을
요구하지 않는다. 다른 모듈 데이터는 해당 공개 contract로 협력하며 Reader라는 이유로 상대 internal/table
경계를 우회하지 않는다.

## 현재 PostgreSQL 구현의 분리 이유

`ownerread/internal/adapter/postgres`는 Account와 Book의 owner-filtered projection·parent/삭제 Guard snapshot을 함께 제공한다.
`account/internal/adapter/postgres`는 현재 Account 생성의 claim·Aggregate Load/Insert·mapping 완료를 담당한다.
두 package 모두 PostgreSQL 구현이며 ownerquery가 별도 인증 모듈·별도 업무 Aggregate·read DB인 것은 아니다.

이 분리는 기존 교차 Account/Book 조회 capability와 신규 Account command capability의 응집도를 따른다.
Reader/Store 계약 분리가 read/write 디렉토리 분리를 의무화하지는 않는다. 한 Aggregate의 Reader/Store가
row mapper·관계 모델을 공유하는 것이 적절하면 같은 postgres package 안의 reader.go/store.go로 둘 수 있다.
현재 ownerquery를 이름만 맞추려고 분할하거나 command Store에 합쳐 공개 계약·snapshot 정책을 바꾸지 않는다.

## 이름과 반환 계약

조회는 `<Aggregate/기능>Reader`, 변경은 `<Aggregate>Store`를 기본으로 한다. Repository라는 용어는
개념 설명에 쓸 수 있지만 같은 종류의 구현을 Store/Repository로 번갈아 이름 짓지 않는다.
ReadOnlyRepository/WriteOnlyRepository라는 이름은 기본으로 사용하지 않는다.

다음은 책임을 보여 주는 **계약 예시**다. Book Aggregate/View/Page/Query의 일부 타입·실제 필드는 생략했다.
현재 production OwnerReader나 ownerread.Bind의 signature를 바꾸는 코드가 아니다.

```go
// Query-side: projection, no mutable Aggregate.
type BookReader interface {
    GetByID(context.Context, account.OwnerID, book.ID) (BookView, error)
    List(context.Context, BookListQuery) (BookPage, error)
}

// Command-side: restore -> domain transition -> conditional persistence.
type BookStore interface {
    LoadByID(context.Context, account.OwnerID, book.ID) (*book.Book, error)
    Insert(context.Context, *book.Book) error
    Update(context.Context, *book.Book, int64 /* expectedVersion */) (
        newVersion int64, err error,
    )
}
```

이 표면을 모든 Use Case가 전부 소비하게 만들지는 않는다. 생성만 필요하면 기존 예제의 BookCreator처럼
Insert 하나만 받는 interface/함수로 좁힐 수 있다. 같은 구현체를 Go의 구조적 interface 만족으로 직접
주입하고 변환 없는 wrapper를 만들지 않는다. 실제 소비가 없는 method·interface·adapter를 선제 생성하지 않는다.
Aggregate/typed domain ID의 노출은 자기 모듈 internal port에 한정한다. 모듈 간 contract에는 내부 Aggregate를 넣지 않는다.

## 메서드 이름과 부재 의미

| 이름 | 의도 | 기본 부재 처리 |
|---|---|---|
| Store.LoadByID | 변경할 Aggregate를 ID로 복원 | ErrNotFound 등 정의한 업무 오류 |
| Reader.GetByID | 단건 View 조회 | 정의한 NotFound 오류 |
| Reader.FindByExternalID 등 | 실제로 optional 결과가 필요한 조회 | `(value, found, error)` 등 명시한 optional 계약 |
| Reader.List / ListByName | 여러 결과·검색 | bounded empty collection/page |

Go initialism은 ID로 쓰므로 ById 대신 **ByID**를 사용한다. 단순 조회는 ByID/ByExternalID/ByLogicalKey처럼
판별 조건을 이름에 드러낸다. Load는 command Aggregate 복원, Get/List는 조회 결과라는 차이를 유지한다.
메서드 이름만으로 인증·Tx·잠금이 보장되는 것은 아니며 owner 필터/Guard/expected 값·잠금 규약은 계약에 명시한다.

단건 조회에서 `(nil,nil)`이나 zero View를 성공처럼 반환하지 않는다. optional이 필요한 경우만 Find와 found
규약을 정의한다. foreign와 absent를 구분해 존재 여부를 누출하지 않고, owned 삭제 상태 공개는 승인된
계약에 따른다. DB/권위 장애를 단순 NotFound나 found=false로 바꾸지 않는다.

Book 이름을 유일 key로 가정하지 않는다. 유일하지 않은 이름은 ListByName 또는 List(Query{Name:...})로
표현하고 LIMIT 1로 임의의 하나를 선택하지 않는다. Store에 ByName 단건 복원이 필요하면 실제 도메인의
유일성·scope·constraint와 변경 의도를 먼저 확인한다. 자연 key가 필요한 것은 실제 그 key로 변경할 때다.

조건 조합이 많으면 GetByOwnerAndStatusAndName...을 계속 추가하지 않고 기능별 Query로 표현한다.
Query는 허용된 filter/sort/cursor/page size만 갖고 raw SQL·외부 임의 column/expression을 받지 않는다.
pagination·정렬·revision pin은 정본 API와 모순되지 않게 정의하며 무제한 전체 목록을 기본으로 하지 않는다.

## 신규 저장과 수정: Insert / Update

기본은 신규 `Insert`와 기존 상태의 조건부 `Update`를 구분한다. JPA처럼 객체의 신규 여부를 추정해
INSERT/UPDATE를 고르는 범용 Save 또는 암묵적 upsert를 기본 계약으로 만들지 않는다. New에서 이미 ID를
부여하므로 ID==0 여부로 DB 신규/기존을 판정하지 않는다. 이전 예제의 Save(expectedVersion)는 기존 상태
수정 의도였으며 이제 Update로 이름을 명확히 한다.

**Insert**는 신규 Aggregate를 저장한다. unique 충돌은 승인된 idempotency replay/conflict와 연결해
검증하고 기존 값이 있다는 이유만으로 덮어쓰지 않는다. 명시적인 upsert가 업무적으로 필요한 경우만
key·허용 변경·동일 payload/owner/pin 검증을 별도 capability로 정의한다.

**Update**는 Load 시점의 expectedVersion과 현재 DB 상태가 일치할 때 저장한다. version 외에 필요한
owner/parent·generation/attempt/lease 조건도 같은 Tx에서 확인한다. 0건 갱신을 성공으로 처리하지 않는다.
NotFound/conflict의 공개 의미는 owner 검증과 정본 오류 계약으로 정한다.

Update의 newVersion은 **현재 Tx 안에서 저장된 값**이다. application은 Runner commit 성공 전 이를
최종 성공 응답이나 외부 이벤트로 공개하지 않는다. 이 반환값을 Aggregate의 임의 SetVersion으로 주입하지
않는다. 한 작업/Tx에서 변경 인스턴스를 사용하고 종료 후 폐기하는 것을 기본으로 한다. 같은 Tx에서 여러
번 저장해야 한다면 expectedVersion 전파와 새 상태 복원 규약을 해당 Store 계약에서 명시한다.

별도 전체 Aggregate 갱신 없이 조건부 pointer/lease/Run 전이를 수행하는 저장은 PublicationStore 등
명시된 원자 capability를 사용한다. DB driver의 affected rows/RETURNING·unique 결과를 검증한다.
아래 기본 규칙을 적용하되 실제 version column·기존 값·constraint는 Aggregate/DB 인계 검토에서 확인한다.
예제 signature나 기본값만으로 DDL·기존 데이터·공개 wire를 변경하지 않는다.

## Version·no-op·충돌·재시도

이 절은 내부 저장 규약이다. 실제 DB column/기존 version/공개 wire를 자동 변경하지 않는다.

| 값 | 소유 의미 |
|---|---|
| Aggregate version | mutable Aggregate의 오래된 변경 검출 |
| deletionGeneration | 해당 Raw/Book 삭제 scope의 실행·발행 유효성 |
| attempt/lease token | 실행 시도·작업 소유권 |
| VersionSet | 계산/schema/policy pin |

신규 mutable Aggregate는 기본 version=0, 하나의 유효한 저장 변경에 +1을 사용한다. Core V1 Account/Book의
version=0 선례와 맞춘 규칙이며 기존 데이터 version을 reset하거나 모든 모델에 column을 추가하지 않는다.
immutable LedgerRevision/Result에는 일반 수정용 version/Update를 일괄 강제하지 않는다.

Domain 업무 메서드는 version을 임의 증가시키지 않는다. 한 작업에서 여러 전이를 수행한 뒤 한 번
Update하는 것을 기본으로 하며 Store가 expectedVersion CAS와 +1을 원자적으로 저장한다. root 불변식에
영향을 주는 child 변경도 같은 concurrency 규약에 참여한다. Publication/lease 등의 독립 capability가
별도 token/CAS를 쓰면 그 불변식과 root version의 관계를 명시해 우회 writer가 되지 않게 한다.

no-op은 현재 owner/parent/삭제 Guard·필요한 command precondition을 확인한 뒤 판정한다. 같은 이름이라는
이유로 검증 전에 성공하지 않는다. 의미 있는 상태 변화가 없으면 불필요한 Aggregate Update/version 증가/
domain event를 생략한다. updatedAt 갱신 자체로 no-op을 변경 작업으로 만들지 않는다. 향후 client
expectedVersion이 필수인 command는 no-op에서도 그 전제를 검사한다. durable idempotency 접수·응답 저장
필요성은 별개다. 실제 필요 시 전이 결과의
changed 등 작은 계약을 사용하고 공통 dirty-tracking/전체 DeepEqual을 강제하지 않는다.

Update 0건은 무조건 version conflict가 아니다. owner/부재/삭제/generation/expectedVersion 등 실패 원인을
같은 Guard·Tx 규약에서 확인할 수 있을 때만 구분한다. foreign와 absent는 동일하게 숨기고, DB 오류를
NotFound로 바꾸지 않는다. 단순 추가 SELECT도 READ COMMITTED의 새 snapshot일 수 있으므로 원인을
소급 확정했다고 주장하지 않는다. 불명확한 조건 실패는 정의한 write conflict로 처리한다.

| 실패 | 기본 복구 |
|---|---|
| 사용자 version conflict | 최신 상태 확인, 자동 덮어쓰기/expectedVersion 갱신 재시도 금지 |
| 삭제/generation/lease 불일치 | 해당 lifecycle의 거절·폐기·제어 처리, 재시도로 유효성 우회 금지 |
| 40001/40P01 known-abort | 명시적으로 replay-safe인 DB-only 단위만 새 Tx에서 제한 retry |
| unique/idempotency 충돌 | 계약에 따른 기존 결과 검증 또는 conflict, generic SQL retry 아님 |
| commit UNKNOWN | 원 key/semantic fingerprint/Run·attempt로 권위 영속 상태 재조회 |
| cleanup 실패·취소·deadline·소진 budget | 자동 DB retry 중단, 원인 보존/필요한 복구 |

DB-only retry는 조회·Guard·업무 판단 전체와 새 binding/Aggregate 복원을 수행한다. 마지막 UPDATE만
반복하거나 실패한 객체를 재사용하지 않는다. Compute/Storage/ACK 같은 외부 I/O는 포함하지 않는다.
UNKNOWN은 SQLSTATE보다 우선하며 새 SELECT 0건만으로 rollback을 단정하지 않는다. 같은 unique key/
fence와 영속 상태로 복구한다. 상세는 ADR-0001을 유지한다. 시도 수/backoff/jitter는 유한 operation 정책으로
정하되 실험의 값을 운영값으로 자동 채택하지 않는다.

서버가 매 요청 최신 Aggregate를 Load하고 CAS하는 것만으로 오래된 화면에서 보낸 수정까지 검출하지는
못한다. client expectedVersion이 필요하면 조회 응답/수정 요청·오류 호환성의 context 계약을 먼저 확정한다.
현재 wire에 version 필드를 자동 추가하지 않는다. 내부 오류와 공개 응답은 [24번](24-error-contracts.md)을 따른다.

## Aggregate 저장 단위와 다수 row

application은 Aggregate 단위로 Insert/Update를 호출하고 adapter가 해당 Aggregate 소속 row들을
변환·저장한다. domain Snapshot/Restore와 private validate 경계를 통과하고 관련 SQL은 같은 실제 Tx에
참여한다. child table마다 application에 CRUD method를 노출해 root 불변식을 우회하지 않는다.

Aggregate 단위 저장은 매번 모든 column을 갱신하거나 child row 전체를 삭제·재삽입한다는 의미가 아니다.
동일성을 보존하며 필요한 변경분만 SQL로 반영할 수 있다. 이 pgx 구조는 JPA의 persistence context/자동
dirty checking을 전제하지 않는다. immutable descriptor와 큰 append-only record 집합을 무조건 Heap에
모으지 않는다. 완전성/hash/manifest를 검증한 bounded staging/publication을 사용한다.

여러 Aggregate의 변경을 하나로 묶는 Tx는 application/workflow가 소유한다. Store가 임의 commit하거나
상대 모듈 table을 직접 갱신하지 않는다. Outbox/idempotency/Guard 변경이 필요한 경우도 정해진 capability와
같은 Tx로 연결한다. rollback은 메모리 Aggregate를 되돌리지 않으며 UNKNOWN은 영속 상태 재조회로 복구한다.

## 단일·대량 저장과 삭제

InsertMany/UpdateMany/SaveAll은 실제 batch 소비자가 있을 때만 추가한다. 추가 시 최소한 다음을 정의한다.

- bounded batch 크기·memory/stream 수명과 중복 ID/payload 처리.
- 전체 원자 저장인지 checkpoint 기반 부분 진행인지, 부분 실패와 재시도 규칙.
- 각 Aggregate의 불변식·owner/Guard·expected version·generation과 결과 대응.
- idempotency/lease/attempt·동일 Tx 참여·UNKNOWN 복구·대량 SQL의 affected rows 검증.

독립 Aggregate의 무제한 SaveAll로 여러 업무를 묶지 않는다. 하나의 Aggregate가 여러 row를 가지는 것은
여러 Aggregate를 batch 저장하는 것과 다르다. 대용량 Revision/Result는 StagingStore/PublicationStore에
필요한 bounded batch 능력을 둔다. 물리 bulk 최적화가 발행 원자성이나 Ledger 불변성을 바꾸면 안 된다.

Delete/DeleteAll 같은 일반 CRUD도 선제 생성하지 않는다. TradingReview 삭제는 Scope Guard·Generation·
Tombstone·Checklist·실제 purge 검증을 거치는 업무다. 물리 purge capability는 해당 lifecycle 규칙에 한정한다.

## Package·기존 구현 적용

계약은 `port/outbound/persistence/book_reader.go`, `book_store.go`처럼 나누고 구현은
`adapter/outbound/postgres/book/reader.go`, `store.go`, 필요한 mapper/query 파일로 분리한다.
read/write라는 directory를 무조건 추가하지 않는다. Reader/Store가 공유하는 순수 row mapping은 같은
기능의 adapter package에서 공유할 수 있다. 공유 pool이 Reader에 command 권한을 노출하는 이유는 아니다.

기존 production은 OwnerReader.Account/Book과 공개 ownerquery.Queries를 사용한다. 새 ByID 규칙을
적용하려고 이번 문서에서 이 API나 실제 persistence 경로를 변경하지 않는다. rename은 실제 소비자와
module/architecture 검사까지 함께 수행하는 별도 코드 변경이다. 현재 Scope 정책 projection을 complete
write Aggregate로 취급하지 않는다.

## 구현 시 필요한 검증

Reader는 owner/foreign/absent/삭제·parent snapshot·허용 filter/empty page·큰 ID를 검증한다. Store는
invalid Restore/Snapshot·Tx 누락/종료·CAS 경합·unique/idempotency·여러 row rollback·UNKNOWN 복구를
실제 PostgreSQL로 검증한다. SQL SELECT인지 이름에 Load가 있는지만 검사해서 command/query 분리를
완료했다고 하지 않는다. 현재 검증 상태와 향후 요구를 구분한다.

언어 표기 근거: [Go initialisms](https://go.dev/wiki/CodeReviewComments#initialisms).
비교 근거: [Spring Data JPA save](https://docs.spring.io/spring-data/jpa/reference/jpa/entity-persistence.html),
[pgx API](https://pkg.go.dev/github.com/jackc/pgx/v5). Reader/Store·Insert/Update 기본값은 이 서비스의 설계 선택이다.
