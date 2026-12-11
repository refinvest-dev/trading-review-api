# ListBooks 착수 범위와 archive metadata 검토

검토/채택 연결일: 2026-11-17. **[ADR-083 채택 정책](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)으로 GetBook/ListBooks metadata 범위는 채택됐다. Domain/GetBook 정합화와 ListBooks Application·격리 Reader/SQL을 구현·검증했다.** [실제 검증 기록](../../engineering/BOOK_METADATA_VERIFICATION.md)에서 수행/미실행을 구분한다. **HTTP·실제 권위·Core/consumer·운영 인계는 별도다.**
[Go 검토 기록](../../engineering/BOOK_METADATA_POLICY_REVIEW.md)에서 선택한 범위와 미실행을 구분한다. 아래 고정 source/기존 차이는 착수 당시 관측이며 정책 채택을 runtime 성공으로 해석하지 않는다.

## 대조한 source

| 소유자 | 기준과 확인 |
|---|---|
| Go | `2648b0db7b92b63d960ff6b3db9012859f521ee9`의 [Book Guard](https://github.com/refinvest-dev/trading-review-api/blob/2648b0db7b92b63d960ff6b3db9012859f521ee9/internal/modules/tradingrecord/internal/domain/book/access.go)·[단건 Application](https://github.com/refinvest-dev/trading-review-api/blob/2648b0db7b92b63d960ff6b3db9012859f521ee9/internal/modules/tradingrecord/internal/application/ownerquery/service.go)·[Reader](https://github.com/refinvest-dev/trading-review-api/blob/2648b0db7b92b63d960ff6b3db9012859f521ee9/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/reader.go). Book/parent ARCHIVED를 보류하며 ListBooks는 없음 |
| Go 목록 기반 | [ListAccounts 검증](https://github.com/refinvest-dev/trading-review-api/blob/2648b0db7b92b63d960ff6b3db9012859f521ee9/engineering/ACCOUNT_LIST_VERIFICATION.md)·[Reader](https://github.com/refinvest-dev/trading-review-api/blob/2648b0db7b92b63d960ff6b3db9012859f521ee9/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/list_accounts.go)·[Scope.ReadRows](https://github.com/refinvest-dev/trading-review-api/blob/2648b0db7b92b63d960ff6b3db9012859f521ee9/internal/platform/database/rows.go). 같은 statement count/page와 bounded typed scan·row 정리의 재사용 기반 |
| Core | `f7fe434a8d65d0d826d9750da0272cb04f8189a5`의 [GetBook](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/book/get/GetTradingBookService.kt)·[ListBooks](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/book/list/ListTradingBooksService.kt)·[목록 SQL](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingBookJpaStore.kt). 단건은 ACTIVE Book/parent, 목록은 삭제 중/실패 parent 거절·ACTIVE child 필터 |
| Core 생성/응답 | [CreateBook](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/book/create/CreateTradingBookService.kt)·[public Response](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/book/TradingBookResponse.kt). 생성/replay ACTIVE 요구와 metadata 조회·public 필드를 구분 |
| Context | `33647a697dab68fe0636f5a8518061cada81f605`의 [ADR-074/075](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/docs/DECISIONS.md)·[P01 후보](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md)·[public OpenAPI](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/openapi/core-api.yaml). archive metadata 허용은 후보이며 public wire/인증 전체 채택이 아님 |

착수 검토에서는 source와 정본/후보의 의미를 대조했고 runtime/HTTP 수용은 실행하지 않았다. 이후 Go 목록·metadata Guard·DB snapshot/취소 검증은 [실제 기록](../../engineering/BOOK_METADATA_VERIFICATION.md)을 따르며 Core JVM·HTTP/소비자 E2E는 여전히 미실행이다.
현재 ListBooks HTTP/권한 후속은 [별도 착수 검토](book-list-http-review.md)를 따른다. 단건 GetBook의 후속 HTTP 증거를 목록으로 확대하지 않는다.
[Book Use Case 카드](account-book-usecases/books.md)와 [판정표](account-book-decisions.md)의 미결 조건을 유지한다.

## 채택한 archive 범위와 기존 차이

아래 metadata는 Account/Book의 이름·상태·고정된 식별/설정 등 조회 projection이다. Ledger/Analysis 결과 조회·Artifact/grant 발급이나
Import/Compute 접수 권한을 함께 부여하지 않는다. 검증된 owner·유효 관계·삭제 Guard가 모든 허용의 전제다.

| 부모 / Book | Core 착수 관측 GetBook | Core 착수 관측 ListBooks | Go 착수 관측 단건 | 채택한 metadata 목표 |
|---|---|---|---|---|
| ACTIVE / ACTIVE | 허용 | 포함 | 허용 | 단건 허용·목록 포함 |
| ARCHIVED / ACTIVE | RESOURCE_DELETED | 포함 | archive 보류 | 단건 허용·목록 포함 |
| ACTIVE / ARCHIVED | RESOURCE_DELETED | 제외 | archive 보류 | 단건 허용·목록 포함 |
| ARCHIVED / ARCHIVED | RESOURCE_DELETED | 제외 | archive 보류 | 단건 허용·목록 포함 |
| 삭제 중/실패·owned tombstone parent | 거절 | parent 오류 | 거절 | 계속 거절; 정상 []로 바꾸지 않음 |
| 허용 parent / 삭제 Book | 거절 | 상태 필터로 제외 | 거절 | 단건 거절·items/total 제외, tombstone도 반영 |

Core의 현재 목록 JPQL은 Book tombstone을 직접 제외하지 않고 parent 확인/items/count도 별도 SQL일 수 있다.
archive 선택과 별개로 삭제 Guard와 동일 snapshot 기술 개선이 필요하다. 위 표의 목록 관측을 실제 동시성 수용 결과로 읽지 않는다.

채택 전 대조한 방향은 다음 세 가지다. 현재 정책은 아래 1번의 metadata 한정 범위다.

1. **권고: GetBook·ListBooks metadata만 일관되게 허용**. 삭제되지 않은 ARCHIVED parent/Book의 metadata를 읽을 수 있게 한다.
   보관과 삭제를 구분하고 목록에 보이는 Book을 클릭해도 같은 metadata를 볼 수 있다.
2. 현재 Core 비대칭을 격리 호환성 기준으로 유지한다. ListBooks는 ARCHIVED parent의 ACTIVE child, GetBook은 ACTIVE parent/Book만 허용한다.
   이관 중 행동 변화는 줄지만 조회 간 차이가 남는다. 이를 선택하면 두 읽기 정책을 명시적으로 분리해야 한다.
3. archive 결정을 보류한다. 공통 Query/Reader·SQL·수용 계획은 유지하되 archive 성공 경로를 runtime에 추가하지 않는다.
   단순히 status predicate를 ACTIVE로 좁혀 새 제품 정책처럼 구현하지 않는다.

**위 1번 metadata 한정 방향을 채택했다.** [ADR-083 채택 정책](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)이 우선하며 위 2/3번은 채택 전 대안 기록이다. 신규 `allowArchived` flag·런타임 토글·정책 enum을 만들어 확정한 정책을 호출자 선택으로 바꾸지 않는다.
정책 자체는 재승인하지 않고 아래의 명시된 격리 구현·수용을 후속 진행한다. 생성/replay·삭제/grant와 다른 후보는 별도다.

### 이번 채택에서 제외하는 P01의 나머지

Context P01은 metadata뿐 아니라 생성 replay·정당한 삭제도 제안한다. 이번 결정은 그 전체 채택이 아니다.

- 신규 CreateBook은 현재 owner의 ACTIVE parent를 계속 요구한다.
- CreateBook replay의 ACTIVE parent/Book 요구와 오류 의미를 변경하지 않는다. metadata 조회 성공을 생성 replay 승인으로 재사용하지 않는다.
- DeleteAccount/Book·control/status·scope overlap/remediation·grant/Artifact·Import/Analysis/재처리·새 Archive API는 결정하지 않는다.
- Book displayName의 public additive 필드(P02), pointer의 known-none/unknown, 인증/오류(P03/P04)·ADR-074/075 전체도 채택하지 않는다.

### 채택 후 변경 영향

| 경계 | 채택 정책을 구현하며 필요한 작업 |
|---|---|
| Context | Book metadata Get/List의 좁은 적용 범위·삭제 우선권·비대상 동작을 명시. ADR-074/075·P01 전체 상태를 승인으로 바꾸지 않음 |
| Go Domain/단건 | Book.Scope.RequireRead의 archive 보류와 단건 오류/테스트를 선택한 metadata 의미로 정합화. owner/관계/MVP·generation·parent/삭제 검증은 유지 |
| Go 생성 | RequireRead 호출자를 실제로 확인. 현재 Book 생성/replay는 자체 Store/ACTIVE 검증을 사용하므로 metadata 변경을 그 경로로 전파하지 않음. 생성 회귀 필수 |
| Core/consumer | 현재 GetBook의 non-ACTIVE→RESOURCE_DELETED·목록 ACTIVE child 필터와 목표 의미 차이를 전파/검증. Go 격리 구현만으로 Core 중계/화면 동작 변경을 완료 처리하지 않음 |
| 검증/활성화 | read matrix·단건/목록 동일성·삭제/foreign 차단과 생성 보존을 실제 검사. HTTP/권위·consumer 검증 전 route 활성화 없음 |

## ListBooks의 공통 구현 범위

[ListAccounts 선례](account-list-implementation.md)와 [실제 검증](../../engineering/ACCOUNT_LIST_VERIFICATION.md)을 재사용하되 부모가 없는 목록과 정상 빈 목록은 구분한다.

| 항목 | 다음 격리 구현 단위 |
|---|---|
| Query | 검증 경로의 OwnerID, path AccountID, Page int64/Size int32. 두 ID canonical positive decimal int64, page >= 0·size 1~100·checked offset |
| Result | BookPage items/page/size/total. 현재 ownerquery.Book projection 재사용. 일반 page는 nonnil items, 범위 밖에서도 실제 total |
| 부모 Guard | same owner Account·owned Account tombstone·lifecycle/generation·venue. 부재/foreign는 NotFound, owned tombstone/삭제 상태는 Deleted, 손상은 Unavailable |
| 항목 가시성 | 같은 owner/parent·삭제되지 않은 Book, 선택한 archive predicate. Book tombstone과 상태 조건을 items/total 양쪽에 동일 적용 |
| 일관성 | parent/parent tombstone·items·total을 한 statement snapshot에서 획득. 별도 GetAccount 후 ListBooks/count를 호출하지 않음 |
| 결과 무결성 | Book ID·owner/AccountID/venue 체인·설정/MVP·lifecycle/generation·정렬·중복·시각·개수/total 검증. 잘못된 projection을 제외하고 성공으로 만들지 않음 |
| 읽기 | Aggregate Restore/Store·ID/clock·멱등 key·receipt/job/outbox·FOR UPDATE/공유/advisory lock·Compute/Storage I/O 없음 |
| 권위/Tx | 필수 AuthorizeOwner callback을 Tx 밖에서 호출, 같은 pool/Runner Scope와 READ COMMITTED. missing/closed/foreign/nested 거절, pool fallback 없음 |

page/size 기본값은 미래 inbound 책임이며 size=0은 오류다. 내부 int64 page를 Core Kotlin Int/public integer의 새 HTTP 상한 채택으로 읽지 않는다.
크기 제한은 Go가 받는 항목 수 제한이다. count/offset·CTE의 DB 비용/성능 예산은 별도 수용이다.

현재 Book contract에는 내부 displayName이 있지만 public TradingBook에는 없다. 기존 public pointer/nullable와 내부 metadata는 별도이며,
이번 목록에 가짜 latest ID·빈 문자열·동적 Analysis 조회를 추가하지 않는다. IANA/이름의 신규 생성 검증을 legacy metadata에 재적용할지도 임의로 결정하지 않는다.

## 작은 Port와 코드 배치

설명용 타입 후보:

```go
type ListBooksQuery struct {
    OwnerID   string
    AccountID string
    Page      int64
    Size      int32
}

type BookPage struct {
    Items []Book
    Page  int64
    Size  int32
    Total int64
}
```

목록 전용 BookListReader는 owner/AccountID/offset/limit를 받아 **parent Found/Deleted/Scope + bounded items/total**을 반환한다.
parent는 nullable 상태와 명시 found flag로 구분하며 zero value Account를 정상 부모로 사용하지 않는다.
Application은 입력/권위 → 짧은 Tx의 Reader → 부모 Guard → 항목/페이지 검사 → commit 뒤 Result 순으로 실행한다.
부모 오류가 있는 snapshot의 count/items는 정상 결과로 노출하지 않는다. count 0은 부모 유효성의 증거가 아니다.

- `contract/ownerquery`에 목록 계약을 두고 `application/book/list.go`에 유스케이스를 둔다. persistence Port는 목록 조회에 필요한 능력을 제공한다.
- adapter/outbound/postgres/ownerquery에 목록 SQL/scan을 둔다. 기능별 작은 interface를 같은 Reader가 만족할 수 있다.
- root book.go가 internal/composition/book.go에 위임해 필수 권위·Runner/Scope와 실행 함수를 조립한다. 기존 단건 Queries/OwnerReader를 giant interface로 키우지 않는다.
- unit은 대상 옆, 실제 DB/모듈·동시성 검증은 tests/integration/booklist에 둔다. 별도 BasePage/CRUD·새 directory depth를 선제 도입하지 않는다.
- 이미 있는 Scope.ReadRows의 동기 소비/Close/Rows.Err·panic/취소 cleanup을 사용한다. 별도 Runner/Scope 구현은 만들지 않는다.

기준은 [Reader/Store](../architecture/23-reader-store-contracts.md), [Tx ADR](../adr/0001-transaction-bound-capabilities.md),
[코드 규칙](../architecture/21-coding-conventions.md)·[package 기준](../architecture/22-package-organization.md)을 따른다.

## SQL 형태 — 착수 후보와 실제 구현 연결

다음은 **채택한 metadata 정책의 착수 당시** 관계/단일 snapshot 설명이다. 이후의 실제 SQL/수용은 위 검증 기록을 따른다.
허용 상태는 ACTIVE/ARCHIVED이며 이후 [실제 Reader](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/list_books.go)의 isolation 확인/typed JSON scan과 SQL·경합/오류를 격리 검증했다. 아래는 착수 SQL 설명이고 전체 구현은 위 source를 따른다. $1=owner, $2=AccountID, $3=offset, $4=limit다.

```sql
WITH parent AS (
  SELECT id, owner_member_id, venue, status, deletion_generation
  FROM trading_accounts WHERE owner_member_id=$1 AND id=$2
), guard AS (
  SELECT row_to_json(a) AS parent_data,
    EXISTS(SELECT 1 FROM trading_deleted_resources d
      WHERE d.owner_member_id=$1 AND d.target_type='TRADING_ACCOUNT'
        AND d.target_id=$2) AS parent_deleted
  FROM (SELECT 1) seed LEFT JOIN parent a ON true
), visible AS (
  SELECT b.id, b.account_id, b.owner_member_id, b.venue, b.display_name,
    b.product_family, b.position_mode, b.settlement_asset, b.review_timezone,
    b.status, b.deletion_generation, b.created_at
  FROM trading_books b JOIN parent a
    ON b.account_id=a.id AND b.owner_member_id=a.owner_member_id
  CROSS JOIN guard g
  WHERE a.status IN ('ACTIVE','ARCHIVED') AND NOT g.parent_deleted
    AND b.status IN ('ACTIVE','ARCHIVED')
    AND NOT EXISTS(SELECT 1 FROM trading_deleted_resources d
      WHERE d.owner_member_id=$1 AND d.target_type='TRADING_BOOK'
        AND d.target_id=b.id)
), total AS (SELECT count(*) AS n FROM visible), page_items AS (
  SELECT * FROM visible ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $3
)
SELECT g.parent_data, g.parent_deleted, total.n, row_to_json(p) AS item
FROM guard g CROSS JOIN total LEFT JOIN page_items p ON true
ORDER BY p.created_at DESC,p.id DESC;
```

guard/total은 각각 한 행을 유지해 parent 부재·삭제 proof와 빈 page를 보존한다. 이 SQL의 row carrier는
업무 deletion control carrier·새 table/Workflow Aggregate를 뜻하지 않는다.

- parent_data=null과 parent_deleted=true는 purged owned parent의 보존된 삭제 proof가 될 수 있다. 단순 빈 목록으로 반환하지 않는다.
- parent_data=null/삭제 proof 없음은 hidden NotFound다. 다른 owner의 parent/tombstone을 먼저 읽어 존재 정보를 노출하지 않는다.
- parent가 유효하고 item=null이면 정상 빈/범위 밖 page다. total은 실제 가시 집합의 count이며 sentinel을 ID=0 항목으로 만들지 않는다.
- JSON을 쓰면 private typed row만 decode해 int64·NULL·시각을 보존한다. 실제 구현에서는 ListAccounts처럼 nullable typed scan도 가능하며
  `map[string]any`/float64로 ID를 변환하지 않는다. 함수/JSON 필드 이름은 wire DTO가 아니다.
- READ COMMITTED 확인과 Rows.Err/Close·원 취소/cleanup 오류 처리, DB 비용/실행 계획 검토는 실제 구현/수용에서 수행한다.
  한 snapshot 내 일관성과 페이지 요청 사이의 고정 snapshot·이미 시작된 응답 철회는 다르다.

## 필수 수용 기준 — 착수 계획과 실제 검증 연결

| 범위 | 검증할 기대 결과 |
|---|---|
| 입력/권위 | owner/AccountID canonical·범위, 음수 page·size 0/101·offset overflow, authority 호출 순서·매번 검증·실패·능력 누락·미리 취소된 ctx |
| parent | own 허용 parent와 foreign/absent·삭제 상태·owned tombstone/물리 purge·손상 구분. child 0개/범위 밖 page에서도 같은 Guard 오류 |
| archive 선택 | 선택한 ACTIVE/ARCHIVED parent×Book 4종의 GetBook/ListBooks 기대값을 고정. 네 조합 Get/List 성공·삭제 우선권을 격리 검증. 실제 Core/consumer·HTTP 수용은 별도 |
| visibility | owner/Account/venue 체인, child 삭제 상태/tombstone 제외와 같은 total. foreign owner/다른 target type tombstone은 own 항목을 숨기지 않음 |
| 페이지/값 | 정상 0개·마지막/범위 밖·최대 안전 offset, nonnil []/정확 total·부분 page·동시각 bigint ID 정렬, 중복/역순/관계·설정/시각 손상 거절 |
| parent snapshot | statement 시작 후 별도 Tx에서 parent 삭제/tombstone commit. 진행 중 응답과 이후 새 statement의 Guard/items/total 상태를 함께 확인 |
| child snapshot | 동시 insert/삭제/선택한 archive 전이 시 items/total 동일 snapshot. 실제 blocker/checkpoint를 관측하고 sleep을 순서 증거로 사용하지 않음 |
| Tx/자원 | missing/closed/foreign/nested·isolation 거절, scan/Rows.Err·취소/deadline·cleanup 관측/최종 pool 반환·commit 오류에서 부분 성공 없음 |
| 비변경/회귀 | metadata 조회의 허용이 생성/replay·grant·업무 접수로 전파되지 않음. 기존 Account 목록/단건·Book 생성/Tx·architecture/build/vet/필수 PostgreSQL/race 회귀 |
| Core/consumer | 채택한 read matrix에 맞춘 Core/Go 결과·오류/페이지·필드 차이와 향후 HTTP/화면 검증. 문서/정적 검사·Go 격리 성공으로 완료 처리하지 않음 |

테스트 DB는 loopback refinvest_integration의 owned 무작위 fixture schema만 사용한다. parent/child snapshot 조정은
fixture-only view/gate 같은 관측 가능한 방법을 검토하며 runtime SQL에 test hook·잠금을 넣지 않는다.
실제 DeletionRequest·전체 writer graph·성능/부하·backup/기존 DB 인계는 별도 수용이다.

## 진행과 완료 경계

이번 완료 대상은 source 대조·archive 좁은 선택/영향·공통 Query/Reader/SQL·수용 계획과 지도 연결이다.
Context ADR-083·Go 설계 연결 뒤 Domain/GetBook metadata 정합화와 ListBooks 격리 구현·실제 DB/회귀 검증을 수행했다.
[검증 기록](../../engineering/BOOK_METADATA_VERIFICATION.md)의 새 read matrix·snapshot·생성/replay 보존과 로컬 fixture 실패/재실행·미실행 조건을 따른다.
이는 ADR-074/075 전체·P01 생성 replay/삭제·HTTP/운영 인계의 자동 전환 승인이 아니다.

새 ListBooks/metadata 단건·SQL/snapshot·취소와 기존 생성/조회/기반 회귀는 격리 실행했다. 실제 authority/HTTP·Core/consumer·전체 writer/운영·성능·UNKNOWN 복구는 실행하지 않았다.
기존 CI와 이번 실제 격리 수용의 증거를 구분하며, 그 성공을 서비스 전체/HTTP 완료로 확대하지 않는다.
