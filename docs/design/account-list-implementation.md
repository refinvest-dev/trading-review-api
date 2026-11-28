# ListAccounts 착수 범위와 Reader 검토

착수 검토/구현 갱신: 2026-11-17. **ListAccounts Application·조회 전용 Reader·같은 Tx 조립을 격리 구현/검증했다.**
[실제 검증 기록](../../engineering/ACCOUNT_LIST_VERIFICATION.md)에서 코드·SQL/경합·취소 수용과 미실행 범위를 확인한다.
제품 정본·착수 시 고정 source·기술 제안·실제 검증을 구분한다. HTTP·실제 Member 권위·ListBooks·migration/운영 인계는 별도다.

## Source와 선택 이유

| 기준 | 고정 source와 확인한 사실 |
|---|---|
| Go | `d57087595d014a45277eb6cd88258b3734d4fda0`의 [조회 contract](https://github.com/refinvest-dev/trading-review-api/blob/d57087595d014a45277eb6cd88258b3734d4fda0/internal/modules/tradingrecord/contract/ownerquery/query.go)·[Application](https://github.com/refinvest-dev/trading-review-api/blob/d57087595d014a45277eb6cd88258b3734d4fda0/internal/modules/tradingrecord/internal/application/ownerquery/service.go)·[PostgreSQL Reader](https://github.com/refinvest-dev/trading-review-api/blob/d57087595d014a45277eb6cd88258b3734d4fda0/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/reader.go). 단건 Account/Book만 있고 List는 없다 |
| Go 조립 | [Module.Bind](https://github.com/refinvest-dev/trading-review-api/blob/d57087595d014a45277eb6cd88258b3734d4fda0/internal/modules/tradingrecord/module.go)·[Account read Guard](https://github.com/refinvest-dev/trading-review-api/blob/d57087595d014a45277eb6cd88258b3734d4fda0/internal/modules/tradingrecord/internal/domain/account/access.go). 같은 실제 Tx·Scope에서 owner projection 조회, ACTIVE/ARCHIVED Account metadata 허용 |
| Core 업무 | `f7fe434a8d65d0d826d9750da0272cb04f8189a5`의 [목록 서비스](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/account/list/ListTradingAccountsService.kt)·[Query](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/account/list/ListTradingAccountsQuery.kt)·[입력 검사](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt). page/size 검증과 현재 Member 공급자를 사용 |
| Core 저장 | [Reader](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JpaTradingAccountReaderAdapter.kt)·[JpaStore](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingAccountJpaStore.kt). owner와 ACTIVE/ARCHIVED, createdAt DESC/id DESC. 목록 JPQL/countQuery에는 tombstone 제외 조건이 없다 |
| Context | `33647a697dab68fe0636f5a8518061cada81f605`의 [public OpenAPI](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/openapi/core-api.yaml)·[Account/Book 후보](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md). 현재 page 계약과 ADR-074/075의 미채택 wire/authority/P01~04를 구분 |

위 표는 구현 전 착수 검토에서 고정한 source다. 이후 ListAccounts 구현/실제 SQL 검증은 위 검증 기록을 따르며 Kotlin runtime·Core HTTP는 실행하지 않았다.

생성과 단건 조회 뒤 목록 조회를 붙이면 기존 projection 경계를 재사용하면서 pagination·가시성·동시 변경 시 응답 일관성을
독립 검증할 수 있다. 삭제 Workflow·Import 접수·HTTP 인증보다 범위가 작고 새 Aggregate/상태/Compute 작업이 필요 없다.
[ListAccounts 카드](account-book-usecases/accounts.md#listaccounts)의 의미를 유지한다.

ListBooks는 이번 단위에 묶지 않는다. Core는 ARCHIVED parent 아래 ACTIVE Book 목록을 허용하지만 GetBook은 ACTIVE parent를
요구하고, Context P01 후보는 ARCHIVED Book까지 metadata로 허용한다. 이 비대칭은 [Book 카드](account-book-usecases/books.md#listbooks)의
별도 결정 사항이다. Account 목록 구현을 Book archive/read/grant·신규 생성 허용의 근거로 사용하지 않는다.

## 첫 구현에서 유지할 의미

| 항목 | 구체 범위 |
|---|---|
| 입력 | 검증 경로가 공급한 OwnerID와 Page/Size. canonical positive decimal int64 owner, page >= 0, size 1~100 |
| 기본값 | page 미지정 0/size 미지정 20은 향후 inbound가 적용. Application의 size=0을 미지정으로 해석하지 않음 |
| 조회 대상 | 같은 owner의 ACTIVE/ARCHIVED Account 중 owned Account tombstone이 없는 metadata. 삭제 진행/실패 상태는 목록과 total에서 제외 |
| 항목 값 | 현재 ownerquery.Account와 같은 ID/venue/displayName/status/createdAt projection. ID는 decimal 문자열로 무손실 반환 |
| 페이지 | items, page, size, total. 항목 없음과 범위 밖 page 모두 비nil 빈 slice와 실제 total, count는 int64 |
| 정렬 | createdAt DESC, id DESC를 SQL과 반환 순서에 함께 적용. 동일 시각에도 id가 tie-break |
| 일관성 | 한 응답의 items와 total은 동일 statement snapshot·동일 owner/lifecycle/tombstone 조건. 서로 다른 page 요청 사이 동결은 보장하지 않음 |
| 상태 변경 | 없음. Aggregate Restore/Store·ID/clock 발급·멱등성 key·request receipt·job/outbox를 추가하지 않음 |
| 접근 검증 | 현재 owner authority 검사는 필수 주입 능력으로 Tx 밖에서 수행. 숫자 OwnerID나 FK는 인증 증명이 아님 |
| 수명 | request ctx 취소/deadline과 Runner 수명을 따름. 브라우저 취소가 다른 장기 작업 취소나 데이터 삭제가 되지 않음 |

ACTIVE/ARCHIVED는 현재 Account 단건/Core 목록과 같은 격리 호환성 범위다. ADR-074/075 전체나 Book archive 정책을 채택하지 않는다.
Core 목록의 tombstone 미참여를 그대로 복제하지 않는다. 삭제 차단 정본과 기존 Go 단건 Guard에 맞춰 목록/total에서 함께 제외하는
기술 방향이며, 이 변경의 실제 Core/HTTP consumer 검증은 후속이다. tombstone과 살아 있는 row가 함께 있는 synthetic 반례도 검증한다.

## Query/Result·작은 Reader·조립

다음은 구현한 내부 [Query/Result](../../internal/modules/tradingrecord/contract/ownerquery/list_accounts.go)의 축약 설명이다. HTTP DTO/public wire 채택을 뜻하지 않는다.

```go
// contract/ownerquery/list_accounts.go: in-process contract; HTTP DTO 아님.
type ListAccountsQuery struct {
    OwnerID string
    Page    int64
    Size    int32
}

type AccountPage struct {
    Items []Account
    Page  int64
    Size  int32
    Total int64
}
```

- page/offset는 Go `int` 크기에 의존하지 않는 checked int64 연산을 우선한다. size 검사 뒤
  `page > math.MaxInt64 / int64(size)`면 곱셈 전에 InvalidArgument로 거절한다. 새 임의 page cap/cursor를 추가하지 않는다.
- Core Query의 Kotlin Int 범위와 public OpenAPI의 format 없는 integer는 서로 같은 상한이 아니다. 위 내부 int64가 HTTP의
  새 허용 범위 채택은 아니며 public relay/decoder 범위는 연결 전에 결정한다.
- Application에는 `AccountListReader` 같은 **목록 하나만 필요한 작은 소비자 interface**를 둔다.
  메서드 후보는 `ListAccounts(ctx, owner, offset, limit)`이며 projection·total을 반환한다. scope/pgx/SQL row를 노출하지 않는다.
- 기존 OwnerReader/Queries에 모든 메서드를 강제로 누적하지 않는다. 기존 PostgreSQL ownerquery Reader가 새 작은 interface도
  만족하도록 할 수 있다. 같은 DTO·서명이면 추가 위임 adapter를 만들지 않는다.
- module root에서 Runner·같은 pool/Scope·목록 Reader·Application·필수 AuthorizeOwner 함수를 연결한 작은 실행 함수를 제공한다.
  실제 authority 구현 대신 쓸 default allow는 없다. 테스트에서만 명시한 synthetic 권위 stub을 사용한다.
- Application은 page/size·owner를 검증하고 권위 확인 뒤 짧은 Runner callback에서 Reader를 사용한다.
  callback 결과는 commit 성공 뒤에만 반환한다. callback/commit 실패면 부분 items/total을 성공으로 반환하지 않는다.
- Scope의 missing/closed/foreign/nested 실패와 READ COMMITTED 검사를 유지한다. 조회라고 pool fallback을 추가하지 않는다.
  일반 조회에는 FOR UPDATE·SHARE·advisory lock을 붙이지 않는다.

상세 경계는 [Tx ADR](../adr/0001-transaction-bound-capabilities.md), [Reader/Store](../architecture/23-reader-store-contracts.md),
[C/Q/Result](../architecture/28-usecase-api-boundaries.md)를 따른다. nil dependency·취소·DB 실패를 정상 빈 목록으로 바꾸지 않는다.
예상 입력 오류는 기존 내부 InvalidArgument, 실행 실패는 기존 Unavailable 계열 의미로 다루되 context/원인 연결을 보존한다.
새 public code/status/message를 이 내부 목록 구현에서 정의하지 않는다.

## SQL 우선안과 확인할 경계

아래는 착수 당시 파라미터·관계·조건·빈 페이지 행을 드러낸 **설명용 SQL 후보**다. $1은 owner, $2는 offset, $3은 limit다.
이후 [실제 Reader SQL](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/list_accounts.go)에 isolation 확인/typed scan을 포함해 구현·격리 검증했다. migration SQL은 아니며 MATERIALIZED/inline·index/query 비용의 부하/실행 계획 수용은 남아 있다.

```sql
WITH visible AS (
  SELECT a.id, a.owner_member_id, a.venue, a.display_name,
         a.status, a.deletion_generation, a.created_at
  FROM trading_accounts a
  WHERE a.owner_member_id = $1
    AND a.status IN ('ACTIVE', 'ARCHIVED')
    AND NOT EXISTS (
      SELECT 1 FROM trading_deleted_resources d
      WHERE d.owner_member_id = $1
        AND d.target_type = 'TRADING_ACCOUNT' AND d.target_id = a.id
    )
), total AS (
  SELECT count(*) AS n FROM visible
), page_items AS (
  SELECT * FROM visible
  ORDER BY created_at DESC, id DESC
  LIMIT $3 OFFSET $2
)
SELECT total.n, p.id, p.owner_member_id, p.venue, p.display_name,
       p.status, p.deletion_generation, p.created_at
FROM total LEFT JOIN page_items p ON true
ORDER BY p.created_at DESC, p.id DESC;
```

1. count CTE는 가시 항목이 0개여도 한 행이다. LEFT JOIN의 모든 item 열이 NULL인 sentinel 행은 []로 변환하고 total은 보존한다.
   `COUNT(*) OVER()`만 사용해 범위 밖 page의 total을 잃거나 NULL을 가짜 ID=0 항목으로 복원하지 않는다.
2. count와 items가 같은 visible 집합을 소비한다. 별도 SELECT count/items, count 후 추가 parent/tombstone 재조회로 분리하지 않는다.
   SQL 최종 ORDER BY도 필요하며 CTE의 내부 순서만 믿지 않는다.
3. item의 bigint는 int64·ID 문자열로, nullable sentinel은 명시적인 NULL 표현으로 scan한다. json map/float64를 경유하지 않는다.
   반환된 projection은 현재 owner/Scope·유효 상태 등 필요한 무결성을 검사한다. 손상 항목을 건너뛰며 성공 total/items를 조작하지 않는다.
4. `Rows.Close`와 `Rows.Err`를 포함해 스캔 실패·ctx 취소·성공 모두 자원을 정리한다. Go heap에 적재하는 항목은 size 이하로 제한한다.
   bounded page는 count/offset·CTE의 DB 비용이 bounded라는 뜻이 아니다. 대량 관계/offset EXPLAIN·DB 메모리/SLO는 별도 수용이다.
5. 조회가 snapshot을 얻은 뒤 삭제가 commit되면 시작된 응답의 항목을 DB Guard만으로 철회하지 못한다.
   삭제 commit 뒤 시작한 새 statement에서는 제외돼야 한다. 테스트에서는 두 순서와 한 응답 내 일관성을 구분한다.

## 코드 배치와 실행 순서

현재 응집된 ownerquery package를 재사용한다. 파일 후보는 다음 범위이며 실제 필요 없는 파일/빈 package를 미리 만들지 않는다.

| 위치 | 책임 |
|---|---|
| contract/ownerquery/list_accounts.go | Query·AccountPage; 기존 단건 projection 재사용 |
| internal/application/ownerquery/list_accounts.go | 입력/권위·작은 Reader 호출·페이지 검증. 주 실행 흐름을 private helper보다 먼저 배치 |
| internal/port/outbound/persistence/account_list.go | 소비자 전용 목록 Reader·결과 계약 |
| internal/adapter/outbound/postgres/ownerquery/list_accounts.go | 같은 statement SQL·bounded scan·NULL/오류/자원 수명 |
| root account.go → internal/composition/account.go | Runner/scope·필수 권위 능력과 작은 실행 함수 조립 |
| 대상 옆의 *_test.go / tests/integration/accountlist | 순수 입력·결과 검증 / 실제 PostgreSQL·조립·snapshot/취소 |

파일별 layer Module 객체나 `list/service/impl` 디렉터리를 추가하지 않는다. 선언·변수명·package 기준은
[코딩 규칙](../architecture/21-coding-conventions.md)·[파일 분리](../architecture/22-package-organization.md)를 따른다.

구현 순서는 Query/Reader·Application 입력/오류 → SQL/명시 Scope → module 조립 → 격리 실제 DB·회귀 검증이다.
Account/Book 생성 Store·ID allocator·Domain 전이를 목록 기능 때문에 변경하지 않는다.

## 필수 수용 기준

아래는 착수 기준이다. [실제 검증/한계](../../engineering/ACCOUNT_LIST_VERIFICATION.md)에 수행한 단위/DB·snapshot·row 수명과 미실행 HTTP·권위·성능/운영을 구분했다. 기존 기술 CI로 새 업무 수용 범위를 확대하지 않는다.

| 그룹 | 실제 검증할 결과 |
|---|---|
| 입력/권위 | 잘못된 owner·page<0·size=0/101·offset overflow 거절. size 1/100·page 0·허용 큰 값 경계, 권위 거절/실패·필수 능력 누락 시 성공 없음 |
| 가시성 | own ACTIVE/ARCHIVED만 포함, 다른 owner·DELETION_PENDING/FAILED·owned tombstone 대상은 items/total 모두 제외. foreign owner tombstone은 own 항목을 숨기지 않음 |
| 빈/범위 밖 | owner 항목 0개 → []/0. offset이 total 이상 → []/실제 total. 마지막 부분 page·sentinel NULL 처리, 빈 slice 직렬화는 향후 HTTP 검증과 구분 |
| 값/정렬 | 동일 createdAt·bigint 2^53 초과 ID tie-break·저장 시각/이름 원문/ARCHIVED 보존. total/page/size 정확·중복/누락/초과 항목 없음 |
| snapshot | SQL이 단일 statement인 경로에서 실제 동시 insert/삭제와 snapshot을 동기화해 items와 total이 함께 전/후 상태를 반영. sleep을 경합 증거로 사용하지 않음 |
| 삭제 순서 | 삭제 commit 뒤 새 조회에서 차단. 이미 시작된 snapshot은 응답 철회 정책과 별개임을 기록. writer 전체/실제 DeletionRequest 수용으로 확대하지 않음 |
| 읽기 성질 | 멱등 mapping·Account/Book·generation/version·ID 상태·job/outbox 변경 없음. row write lock 없이 기존 writer와 진행 가능 |
| 오류/수명 | context 취소/deadline, scan/Rows.Err·잘못된 projection·Runner commit 실패면 부분 성공 없음, rows 반환/정리. 오류를 []/0으로 숨기지 않음 |
| Tx 경계 | missing/closed/foreign Scope·nested Runner 거절, pool fallback 없음. READ COMMITTED 밖을 묵인하지 않음 |
| 회귀/한계 | 기존 단건/생성·build/vet/import-boundary·실제 PostgreSQL/race 검사. 큰 offset/count 계획·실제 authority/HTTP·운영은 별도 실행/미실행 기록 |

추적 근거는 기존 카드의 TR-I01/15·공개 페이지 계약이다. AUTH-002의 foreign 단건 숨김 시나리오를 새 목록 전용 canonical
assertion으로 재명명하지 않는다. 실제 DB snapshot은 fixture 전용 gate와 backend blocker·별도 commit으로 검증했고, fixture 실행과 whole-writer 수용을 구분한다.

## 완료와 다음 연결

착수 검토 뒤 ListAccounts Application/Reader·Tx-bound 조립과 실제 PostgreSQL/동시 변경·취소·row 수명 테스트를 수행했다.
[검증 기록](../../engineering/ACCOUNT_LIST_VERIFICATION.md)의 실제 수용과 초기 취소 테스트 실패/보완·미실행 범위를 따른다.
HTTP/Member 권위·ListBooks·큰 offset/count 성능·운영 DB 인계·전체 writer/실제 commit 응답 유실 복구는 수행하지 않았다.
HTTP 연결에는 ADR-074/075의 해당 authority·wire/오류·consumer 의미를 먼저 확정한다. ListBooks archive·삭제/Import는 별도 단위다.

후속 [Account 목록 HTTP/위임 적용](account-list-http-review.md)은 ADR-087 AL-P01~04가 채택됐다. 현재 in-process 구현의 실제 검증과 schema/새 profile/HTTP/Core consumer·AL-A01~12 미실행을 구분한다.

후속 [wire/consumer 계약](account-list-wire-contract.md)은 정적으로 반영했다. 기존 in-process/정책/초기 source 기록과 실제 목록 profile/HTTP·AL-A01~12 미실행을 구분한다.
