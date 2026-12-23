# Account/Book 소유자 단건 조회

상태: 첫 업무 조회 단위. [실행 기반](16-runtime-foundation.md)에 더해 TradingRecord의 실제
module.go·순수 소유권/lifecycle 정책·조회 Use Case·PostgreSQL adapter·Tx bridge를 구현했다.
공개 HTTP, 사용자 인증, 생성/수정/삭제 command, migration은 연결하지 않았다.

후속 [ListAccounts 격리 구현](../../engineering/ACCOUNT_LIST_VERIFICATION.md)은 목록 전용 Reader와 Scope.ReadRows를 사용한다. 단건과 목록 유스케이스는 각각 `ownerread/internal`의 `application/account`와 `application/book`에 있다. 아래 단건의 과거 범위와 현재 전체 구현을 구분하며 [현재 상태](../../engineering/IMPLEMENTATION_STATUS.md)를 따른다.

## 범위와 정본

context ADR-072, DOMAIN의 TR-I01/TR-I02, Trading Review의 Account/Book 정의와 persistence ownership을
적용한다. 현행 Core의 V1 Account/Book/삭제 tombstone과 V5 Book pointer를 대조했다. 실제 관측과
source revision은 [검증 기록](../../engineering/ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md) 및
[DB profile](../../engineering/account-book-schema-profile.json)에 둔다. 제품 계약을 복제하거나 새
Core→Go wire를 이 문서에서 정의하지 않는다.

현재 내부 Request는 기존 DB의 canonical positive decimal `int64` ID 문자열을 받는다. `OwnerID`는
검증된 principal의 내부 Member ID여야 한다. body/header에서 받은 owner 값은 인증 근거가 아니다.
Go가 Member table을 읽어 인증 authority를 대신하지 않는다. 향후 외부 ID 표현 변경 시 adapter
경계와 context 계약에서 함께 결정한다. `float64`나 `map[string]any`를 ID 변환에 사용하지 않는다.

## 패키지와 호출

```text
bootstrap.NewOwnerQueries(pool, runner)
  → Runner.Run
    → ownerread.Bind(pool, scope)
      → ownerread/internal/application/account.Getter 또는 application/book.Getter
        → ownerread/internal/adapter/postgres.Reader의 Account 또는 Book 메서드
          → platform/database.Scope.Scan
```

`contract/ownerquery.Queries`는 Account/Book 두 단건 조회와 value projection만 제공한다. Application은
module root·pgx·기술 Scope를 받지 않는다. 조립 코드가 트랜잭션에 묶인 Reader의 메서드를 각 Getter에 주입하고 두 Getter를 공개 `Queries`로 묶는다. bootstrap은 공개 contract를 사용한다.

조회는 공유 typed ID와 순수 access policy만 소비한다. Book의 policy는 `ownerread/internal/domain`, Account의 policy는 Account 생성의 재요청 응답과 함께 쓰므로 `internal/domain/accountstate`에 있다.
조회용 projection을 완전한 쓰기 Aggregate라고 부르지 않는다. 생성/변경을 구현할 때 name/timezone,
불변 속성·version·상태 전이와 복원 규칙을 가진 Aggregate를 해당 모듈에 추가한다. BaseAggregate나
빈 application/port/adapter 계층을 미리 만들지 않는다.

다음은 조립부에서의 실제 API 형태다. pool/runner/ctx와 검증된 principal은 기존 조립 자원이다.

```go
queries, err := bootstrap.NewOwnerQueries(pool, runner)
if err != nil { return err }
view, err := queries.Book(ctx, ownerquery.Request{
    OwnerID: validatedMemberID,
    ResourceID: bookID,
})
```

이 함수를 runtime HTTP mux에 mount하지 않았다. 신규 route는 서비스 인증과 서명된 사용자 위임,
Member 상태 연계, error/trace wire를 context에서 확정·구현한 뒤 연결한다. health/readiness의 현재
의미는 바뀌지 않으며 DB probe 성공이 업무 준비를 뜻하지 않는다.

## 조회 snapshot과 삭제

각 Account 조회는 소유자 필터를 적용한 Account와 owner-scoped tombstone을 한 SQL statement에서
읽는다. Book 조회는 Book·동일 owner의 상위 Account·두 tombstone을 한 statement에서 읽는다.
metadata column을 명시적으로 선택하며 Ledger/result/raw object를 읽지 않는다.

READ COMMITTED를 필수로 확인한다. REPEATABLE READ/SERIALIZABLE scope는 이 조회 profile에서
`ErrUnavailable`로 거절한다. Runner 자체의 다른 isolation 지원을 제거하는 결정은 아니다.
같은 bound capability를 재호출해도 SQL과 현재 Guard를 다시 읽고 이전 projection으로 허용하지 않는다.
한 statement snapshot으로 parent/status/tombstone 판정 간 READ COMMITTED snapshot 차이를 피한다.

일반 조회에는 `FOR UPDATE`를 추가하지 않는다. 삭제 writer가 Account→Book을 잠근 채 미commit인
동안 시작한 조회는 이전 committed snapshot을 읽을 수 있다. 삭제 commit 뒤 시작한 새로운 조회는
차단된다. 이미 시작된 조회의 응답 철회까지 보장하지 않는다. 장기 reader, grant 발급, write/publication의
scope lock·generation 재검증을 이 조회 capability로 대체해서는 안 된다.

| 상황 | 내부 결과 |
|---|---|
| 정상 owner의 ACTIVE Account/Book | projection |
| 다른 owner 또는 없는 ID | 같은 `ErrNotFound`, metadata 없음 |
| owned tombstone, DELETION_PENDING/DELETION_FAILED | `ErrDeleted`, metadata 없음 |
| ACTIVE Book의 상위 Account가 삭제 중 | `ErrDeleted` |
| Account가 ARCHIVED | Account projection 유지 |
| Book 또는 상위 Account가 ARCHIVED | ADR-083 metadata 허용을 격리 구현/검증; owner/관계/삭제 Guard 유지 |
| parent chain/venue/product/mode/settlement 또는 lifecycle/generation 불일치 | 거절, metadata 없음 |
| nil/종료/다른 pool의 Scope, DB 오류, schema 누락 | `ErrUnavailable`, Pool fallback 없음 |
| 잘못된 ID, overflow/비정규 표기 | `ErrInvalidArgument`, Application에서 persistence 호출 안 함 |

오류는 in-process 분류이며 HTTP status/header/schema를 확정한 것이 아니다. Context 취소/deadline은
표준 오류로 유지한다. 공개 contract에 pgx 오류·SQL 원문을 wrapping하지 않는다. Tx commit/cleanup
단계에서 실패해도 bridge는 이미 읽은 projection을 반환하지 않는다.

현재 generation 검사는 Core baseline의 Account/Book 전체 삭제 의미만 다룬다. Raw-only generation이나
불변 source deletion generation을 여기에 합치지 않는다. 제어 경로의 purge/ACK 권한도 이 정상 조회
capability와 별개다.

## 발견한 미확정 사항

Core의 Account get은 ARCHIVED를 반환하지만 Book get은 Book/Account가 ACTIVE가 아니면
RESOURCE_DELETED로 처리한다. 공개 status enum에는 ARCHIVED가 있고 Book archival semantics는
이 문서의 최초 구현 당시에는 충분히 정의되어 있지 않았다. 착수 당시 Go 코드는 archived를 `ErrUnavailable`로 보류했지만 후속 [ADR-083 채택 정책](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)은 Book metadata Get/List를 채택했다.
[정책 연결](../../engineering/BOOK_METADATA_POLICY_REVIEW.md) 뒤 [metadata/GetBook·ListBooks 격리 검증](../../engineering/BOOK_METADATA_VERIFICATION.md)을 수행했으며, 실제 인증/query/error·기존 데이터/consumer·HTTP 조건은 여전히 별도다. 격리 구현/검증이 Core runtime·실제 HTTP/consumer와 완전히 호환됨을 증명하지 않는다.

integration DB의 public Account/Book columns·21개 제약과 composite owner FK를 읽기 전용으로 관측했다.
`public.flyway_schema_history`는 관측되지 않았다. 다른 schema/history 설정과 실제 인계 DB는 미조사이며
baseline을 정하거나 기존 migration을 재실행하지 않는다. profile은 read adapter의 호환성 조사이며
production schema 검증·migration authority 인계 완료가 아니다.

## 후속

실제 인증/wire·archive 의미와 migration baseline/history를 확정한 뒤 Account/Book 생성·멱등 접수와
초기 Guard 쓰기 경계를 구현한다. owner query의 snapshot을 write permission으로 재사용하지 않는다.
전체 SQL writer/삭제 체크리스트·Analysis·Compute/ACK·복합 재처리와 G01~G06의 잔여 조건은 유지한다.

## 계약·DB 후속 조사

[18번 문서](18-owner-query-contract-handover.md)에 미채택 ADR-074의 archive metadata GET 제안과
runtime 변경 전 조건을 둔다. [DB 조사](../../engineering/OWNER_QUERY_HANDOVER_REVIEW.md)에서
integration filename 장부를 확인했지만 source 전체 적용/체크섬/실제 인계 DB의 증거는 아니므로
baseline은 보류한다. 기존 Go의 ARCHIVED Book/parent 거절과 HTTP 미연결 상태는 유지한다.
