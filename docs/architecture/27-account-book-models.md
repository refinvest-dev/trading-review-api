# Account/Book 생성·복원 모델

상태: Account/Book의 실제 Domain 모델과 경계 규칙. Aggregate는 자체 private field를 소유하며
Snapshot은 복원/저장 경계 값으로 명시 변환한다. ownerquery는 기존 Scope projection을 계속 사용한다.
CreateAccount·CreateBook의 격리 Store/멱등 접수는 각 [Account](../../engineering/ACCOUNT_CREATION_VERIFICATION.md)·[Book 검증](../../engineering/BOOK_CREATION_VERIFICATION.md)을 따른다.
공개 endpoint·실제 Member 권위·migration 인계 완료를 뜻하지 않는다. 이 문서는 코드 설명이며
[상세 Domain 카드](../design/account-book-domain.md)의 권장안/차이를 함께 읽는다.

## 소유권과 코드

- [Account](../../internal/modules/tradingrecord/internal/domain/account/account.go)와
  [Book](../../internal/modules/tradingrecord/book/internal/domain/book.go)은 자기 private state를 소유한다.
- typed ID는 [ident](../../internal/modules/tradingrecord/internal/domain/ident/ident.go), 두 모델이 같은 의미로 쓰는 상태·삭제 세대 규칙은
  [lifecycle](../../internal/modules/tradingrecord/internal/domain/lifecycle/lifecycle.go)에 있다. 여러 기능이 Aggregate 없이 쓰기 위한 값이다.
- 저장된 `Snapshot`과 무결성 검사는 [accountstate](../../internal/modules/tradingrecord/internal/domain/accountstate/snapshot.go)와
  [bookstate](../../internal/modules/tradingrecord/internal/domain/bookstate/snapshot.go)에 있다. 삭제와 Import는 이 값만 읽고 `Account`와 `Book`을 만들지 않는다.
- [displayname](../../internal/modules/tradingrecord/internal/domain/displayname/name.go)은 두 모델이 실제 공유하는
  작은 값 검증이다. 공통 BaseAggregate/Entity/Store나 사용하지 않는 event queue를 만들지 않았다.
- 신규 Root ID는 [Snowflake ADR](../adr/0002-durable-snowflake-allocation.md)의 생성 능력에서 받아 명시 전달한다.
  Domain은 생성 알고리즘·DB·clock을 모른다. 다른 업무 모듈에는 Aggregate/Snapshot을 공개하지 않는다.

## 생성·복원·변경·저장

| 경계 | 현재 구현 |
|---|---|
| New(params, now) | 양의 typed ID·필수 값·MVP 조합·시각 검증, ACTIVE/generation 0/version 0 |
| Book.New(parent, params, now) | ACTIVE Account의 `AccountParent` 값에서 owner/account/venue 계승. 저장된 Account 전체의 검증은 Book Store가 잠금 안에서 한다. parent-child 시각 순서는 강제하지 않고 자기 시각 불변식 유지 |
| Restore(snapshot) | 저장 identity/status/generation/version/latest reference 보존, 불변식 재검증, ID/시각/이벤트 생성 없음 |
| private validate | zero/nil 객체·필수 값·상태/generation·음수 version·시각 순서·Book 조합 검증 |
| Rename(name, now) | 유효/ACTIVE 상태·이름·시각 확인 후 candidate 검증과 대입; 실패 시 원본 보존 |
| 같은 이름 | 상태 전제를 먼저 확인하고 changed=false; updatedAt/version 변경 없음 |
| Snapshot() | 저장 검증 후 값 반환, Book의 optional pointer를 복사; SQL row/HTTP DTO가 아님 |

ID()/Name()은 유효 receiver용 값 getter다. 임의 setter·SetVersion·SetOwner·SetLatestRevision은 없다.
Domain 전이는 version을 올리지 않는다. 후속 Store가 expectedVersion CAS와 +1을 같은 Tx에서 저장한다.
사용할 instance는 한 Use Case/Tx가 소유하며 rollback이 메모리 객체를 복구한다고 가정하지 않는다.

```go
accountModel, err := account.New(account.NewParams{
    ID: generatedAccountID, Owner: verifiedOwnerID,
    Venue: "BINANCE", DisplayName: "거래 계정",
}, pinnedNow)
if err != nil { return err }
bookModel, err := book.New(accountModel, book.NewParams{
    ID: generatedBookID, DisplayName: "거래 기록",
    ProductFamily: "LINEAR_PERPETUAL", PositionMode: "ONE_WAY",
    SettlementAsset: "USDT", ReviewTimezone: "Asia/Seoul",
}, pinnedNow)
```

이 예시는 module 내부 작성 안내다. 두 ID/owner/now는 앞 단계에서 명시 공급하고 error 이후 흐름과
저장/Tx는 생략했다. accountModel snapshot이 현재 DB Guard나 인증된 principal을 증명하는 것은 아니다.

## 값·시간·legacy

이름은 원문을 trim/정규화하지 않고 유효 UTF-8·NUL 없음·Unicode code point 1~100개를 검사한다.
OpenAPI maxLength/PostgreSQL character length에 맞추며 Kotlin String.length의 UTF-16 code unit과
보충 평면 문자에서 달라진다. 생성 API/legacy compatibility 검증에서 이 차이를 명시한다.

metadata 시간은 전달받은 instant를 UTC/monotonic 없는 값으로 보관하고 nanosecond를 임의 truncate하지 않는다.
zero/표현 범위 밖 시간·updatedAt<createdAt를 거절한다. PostgreSQL 저장 precision은 후속 adapter에서 확정한다.
원본 거래 timestamp/hash에는 이 모델의 metadata 규칙을 적용하지 않는다.

Book.latestLedgerRevisionID는 nil 또는 기존 UUID의 opaque 참조다. Snapshot 입출력에서 pointer를 복사하고
형식을 검사하되 기존 값을 재발급·Snowflake 변환하지 않는다. 신규 Ledger ID 저장/참조 인계는 별도 gate다.
ARCHIVED/deletion 상태는 Restore할 수 있으나 새 생성·rename 허용이나 기존 Book 조회 archive 정책을 넓히지 않는다.

## IANA timezone 이름

[고정 이름 목록](../../internal/platform/ianazone/iana_names.txt)은 Go 1.27.3
GOROOT/lib/time/zoneinfo.zip의 entry 이름 598개만 추출한 것이다. offset/DST rule은 포함하지 않는다.
Book과 ImportSession이 실제 공유하는 platform/ianazone leaf에서 go:embed로 컴파일해 Domain이 time.LoadLocation/파일/ZONEINFO/서버 Local에 의존하지 않는다. Book.ValidReviewTimezone은 기존 API를 같은 판정으로 위임한다.
이름·alias 원문을 보존하며 Local·임의 고정 offset·없는 이름은 거절한다. 실제 Compute의 timezone rule은 변경하지 않는다.

```sh
python scripts/update-timezone-names.py --goroot <Go-SDK-root> --check
```

목록 갱신은 --check 없이 생성하고 source SDK·이름/alias 변경·legacy 값 호환성을 리뷰한 뒤 hash pin과
문서를 함께 수정한다. 검증 hash는 f19bc5fd1c91d82ab3385221111534039d5d703397f9a71e5c20678720992738이다.
.gitattributes가 LF checkout을 고정한다. 과거 JDK/다른 tzdb catalog의 차이는 저장 값 조사에서 확인해야 한다.

## 오류와 다음 소비자

New 입력 이상은 해당 모델 ErrInvalidInput, Restore/zero 저장 상태는 기존 account.ErrInvalidState다.
inactive parent·전이·시각·이름 오류는 의미가 있는 작은 sentinel로 구분하며 원문 값을 포함하지 않는다.
이는 새 public code/status/message를 정의한 것이 아니다. [24번](24-error-contracts.md)의 경계 mapping을 따른다.

CreateAccount·CreateBook의 실제 Store/Use Case는 위 검증 기록을 따른다. 다른 업무·공개 API·운영 인계는
[현재 구현 상태](../../engineering/IMPLEMENTATION_STATUS.md)와 관련 설계/채택 조건으로 구분한다.
현재 Domain 내부 표현 변경을 새 업무 endpoint나 소비자 없는 Update의 추가 근거로 사용하지 않는다.
현재 parent/owner·Scope Guard·tombstone·잠금 순서·멱등성은 같은 DB Tx에서 다시 확인해야 한다.
이 모델의 Rename을 새 public endpoint로 자동 노출하거나 Snapshot을 화면 DTO로 직렬화하지 않는다.
검증 증거는 [보고서](../../engineering/ACCOUNT_BOOK_MODEL_VERIFICATION.md)를 따른다.
