# Account·Book 도메인 상세 설계 검토안

상태: **구현 전 검토안**. 정본의 현재 규칙, Core/Go 구현 사실, 이번 권장안을 구분한다.
새 업무 코드·DDL·API 계약을 변경하지 않는다. 권장안은 제품 정책의 채택 또는 구현 전환 승인이 아니다.
검토 기준: 2026-11-09, Go `cc7b703764d299f4ee74ea06263d4516ee4473df`,
context `8aaebfd638bec8c6463250436fe41dd1acb42865`, Core `38a804392af4f83f748da204f0265c4f8fc60215`.

이 문서는 Go 모델의 책임과 수정 후보를 설명한다. 제품 불변식·공개 schema·Acceptance의 정본은
context이며 복제하지 않는다. [전체 설계 순서](../../engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)와
[Command/Query/Result 경계](../architecture/28-usecase-api-boundaries.md)를 함께 읽는다.

## 책임 지도와 Aggregate 경계

```text
Core Member (다른 서비스의 identity)
  ← Account.owner 참조
TradingRecord module
  Account Aggregate ── ID/owner/venue 관계 ── Book Aggregate
                                             ├─ ImportSession·Revision은 별도 경계
                                             └─ latest pointers의 변경 권위
Analysis module ── Record의 공개 Revision/Guard 계약만 사용
Workflow ── 삭제·복합 재처리를 조율; 자체 Aggregate 없음
```

Account가 모든 Book을 collection으로 보유하거나 Book이 모든 Session/Revision을 인메모리로 로드하지 않는다.
각 Aggregate의 크기는 그 불변식을 판정하는 데 필요한 값으로 제한한다. 부모·자식 관계나 FK만으로
하나의 Aggregate로 합치지 않는다. 다중 Aggregate의 원자성은 Application·Guard·같은 DB Tx로 보장한다.
다른 모듈에 Account/Book/Snapshot을 노출하지 않는다. 필요한 값만 공개 contract로 전달한다.

### Account 카드

| 항목 | 설계 기준 |
|---|---|
| 의미 | 사용자가 선언한 venue account container. 검증된 Binance 연결/거래소 소유 증명의 의미가 아님 |
| Root·저장 | Account 자신. Book 목록/Compute 상태/Member entity를 소유하지 않음 |
| 고정 관계 | service-issued Account ID, owner, venue, createdAt. rename·삭제·재시도로 교체하지 않음 |
| 변경 상태 | displayName, lifecycle status, Account deletion generation, updatedAt, optimistic version |
| 생성 | 명시 ID·검증된 owner에서 얻은 값·업무 입력·명시 시각으로 New. ACTIVE/generation 0/version 0 |
| 복원 | 저장 상태를 Restore로 검증·재조립. ID/시각 재발급·기본 ACTIVE 치환·이벤트 생성 없음 |
| 삭제 | scope 전체 접근 차단과 subtree 삭제 요청을 조율. Member/다른 Account는 보존 |
| 제외 | API credential, raw exchange account reference, 서명 토큰, Book collection, 장기 작업 deadline |

externalAccountReference는 제품 문서의 선택적 개념이다. 현재 public 생성 입력·Go 모델에 없는 필드를
선제 추가하지 않는다. displayName은 identity/유일 key가 아니며 이름이 같아도 같은 Account로 합치지 않는다.
Member FK는 참조 무결성이다. 존재하는 Member row나 Domain OwnerID만으로 현재 사용자 권한을 증명하지 않는다.

### Book 카드

| 항목 | 설계 기준 |
|---|---|
| 의미 | 같은 venue/productFamily/positionMode/settlement의 독립 거래 복원 경계 |
| Root·저장 | Book 자신. Account와 별도 Aggregate이며 parent ID/owner/venue를 일관되게 참조 |
| 고정 관계 | Book ID, accountId, owner, venue, productFamily, positionMode, settlementAsset, createdAt |
| 변경 상태 | displayName, lifecycle/generation, updatedAt/version, Record 소유 latest pointers |
| 생성 | 현재 ACTIVE·소유 일치 Account 아래에서 MVP 조합 확인. 초기 latest pointer 없음 |
| 복원 | 기존 identity/조합/zone/status/generation/version/nullable 참조 보존. 현재 부모 조회를 Restore 안에서 하지 않음 |
| 삭제 | 해당 Book subtree만 차단·purge. Account와 다른 Book은 보존 |
| 제외 | Account mutable 객체의 보관, Revision/Analysis 본체, SQL/HTTP DTO, 전체 거래 record collection |

Book의 reviewTimezone은 명시 보관 값이며 변경 기능은 현재 surface에 없다. import의 sourceTimezone/
reviewTimezone과 Revision에 고정하는 값은 각 입력의 별도 계약이다. 모든 Session zone이 Book과 같아야
한다는 규칙을 이 카드에서 새로 추가하지 않는다. 정확한 pin/변경 의미는 Import 상세 설계에서 대조한다.

## 필드와 검증 권위

| 값 | Domain이 보장할 것 | Application/저장 경계에서 추가 보장할 것 |
|---|---|---|
| Account/Book ID | 해당 Root typed ID, 유효 범위·필수 값 | 신규 Snowflake 발급·기존 ID 보존·중복 제약·wire 문자열 변환 |
| owner | 유효한 참조 값·생성 뒤 불변 | 검증된 actor 유래, 현재 Member 권위, foreign/absent 존재 숨김 |
| accountId/venue | Book 내부 관계 값 보존, 허용 조합 | 현재 DB parent와 owner/venue 일치, tombstone/Guard, 동시 삭제 차단 |
| displayName | 허용 문자열과 원문 보존 | JSON 입력 유효성, fingerprint 원문, DB character length/인코딩 |
| product/mode/settlement | MVP 허용 조합. 서로 다른 복원 경계 혼합 금지 | 실제 source/Compute 결과와 고정 입력의 일치 검증 |
| reviewTimezone | 허용된 IANA 이름, 원문 보존 | 승인 catalog/legacy 호환성, Compute rule/version pin |
| lifecycle/generation | 알려진 상태·유효 조합·허용 전이 | 현재 Scope Lock·generation·tombstone과 함께 원자 저장 |
| createdAt/updatedAt | 유효 instant, 객체 안의 updatedAt >= createdAt | clock 공급·필드별 DB/wire precision, authoritative 저장 결과 |
| version | 저장 snapshot의 non-negative 값 보존 | 신규 0, 실제 변경의 expectedVersion CAS/+1·overflow·affected row 검사 |
| latest pointers | optional 참조 형식·복사·불변 본체와 구분 | 같은 owner/Book·공개 완료 결과·pin/lineage·최종 publication 원자성 |

현재 Go OwnerID는 account 패키지에 있고 Book이 사용한다. 이 참조만으로 leaf ID package를 선제 분리하지 않는다.
신규 Aggregate Snowflake 결정은 유지한다. legacy UUID Revision/Run/FK를 bigint로 cast하거나 재발급하지 않는다.
발급기의 per-ID DB 왕복·node registry·seed·장애/복구 선택은 [기존 검토 목록](../../engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)에 남긴다.

## New·Restore·행동·저장의 분리

| 경계 | 책임과 실패 의미 |
|---|---|
| New | 새 입력과 초기 불변식 검증. 외부 ID/clock 호출 없이 생성. 실패는 입력 또는 명시된 parent 전제 오류 |
| Restore | 저장 snapshot의 구조/상태 검증. 새 입력 요청 오류로 재분류하지 않음. 손상·미지원 이력은 저장/호환성 문제 |
| private validate | zero/nil·필수 값·내부 불변식의 순수 검사. DB 조회·권한 RPC·이벤트 발행 없음 |
| 업무 행동 | 전제 확인 → candidate 상태 검증 → 성공 시 적용. 실패는 원본 보존 |
| Snapshot/getter | 값 또는 필요한 깊이의 복사. SQL row/HTTP response 자동 변환에 쓰지 않음 |
| Store Insert/Update | 저장 전 유효성, 현재 Guard·CAS·제약 검사. commit 전 저장 반환값을 외부 성공으로 공개하지 않음 |

New 검증만으로 Restore/전이의 불변식을 대신하지 않는다. 반대로 Restore에서 client용 신규 허용 범위만
무조건 적용해 legacy를 손상으로 판정해서도 안 된다. 현재 Go는 Restore에도 MVP/catalog 검증을 적용한다.
지원 밖 저장 값이 실제 있으면 source/제약/과거 정책을 조사해 명시 복원 정책을 정한다. RestoreUnchecked나
조용한 default/문자열 치환으로 통과시키지 않는다.

### Go 객체 형태와 변경 API

현재의 `type Account struct { state Snapshot }`·private field·New/Restore 분리를 유지하는 방향을 권장한다.
Go struct의 zero value가 자동으로 유효 Aggregate라는 전제를 두지 않는다. mutable instance는 한 Use Case/Tx가
소유하고 goroutine 사이 공유하지 않는다. rollback은 이미 변경한 메모리 상태를 되돌려주지 않는다.

ID()/Name()처럼 실제 소비 getter만 두고 Get 접두어·모든 필드용 getter/setter를 강제하지 않는다.
SetOwner/SetStatus/SetVersion/SetLatestRevision 같은 임의 변경은 제공하지 않는다. Snapshot의 선택 pointer/
slice/map은 alias를 끊는다. 기존 Book의 nullable Revision pointer 복사는 유지할 방향이다.

다음은 **호출 경계 설명 예시**이며 신규 함수 계약/전체 Use Case 구현이 아니다. 저장·인증·멱등/오류 처리는 생략했다.

```go
// module 내부: generatedID, verifiedOwner, pinnedNow는 Application에서 공급.
model, err := account.New(account.NewParams{
    ID: generatedID, Owner: verifiedOwner,
    Venue: "BINANCE", DisplayName: command.DisplayName,
}, pinnedNow)
if err != nil {
    return err // 실제 Application은 입력/의존성 경로에 맞게 변환.
}
saved, err := model.Snapshot()
if err != nil {
    return err
}
restored, err := account.Restore(saved) // 예시의 값 왕복일 뿐 DB 저장/조회가 아님.
_ = restored
return err
```

Rename은 기존 코드에 있지만 현재 public Use Case/endpoint는 없다. 모델이 제공한다고 신규 API·Store.Update를
만들지 않는다. 기존 Rename을 후속 구현에서 유지한다면 ACTIVE·이름·시각 검사 뒤 동일 이름은 changed=false,
timestamp/version 변경 없음이라는 기준을 검토한다. no-op도 현재 사용자/Guard/전제 검사를 우회하지 않는다.
신규 저장은 Insert, 실제 수정 소비자가 생기면 Update(expectedVersion)다. 범용 Save/upsert/SaveAll은 도입하지 않는다.

### Book 생성에서 부모를 받는 방법

**권장안: 현재 `book.New(parent *account.Account, params, now)`를 우선 유지한다.** 두 타입은 같은 모듈의
서로 다른 내부 Aggregate다. 다른 Aggregate의 순수 값을 읽는 것 자체는 Aggregate 소유권 침해가 아니다.
Book에 parent 포인터를 보관·변경하지 않고 생성 순간 owner/account/venue를 복사하며, Account가 Book을
내부 Entity로 소유한다고 해석하지 않는다. 현 단계에서 wrapper/추가 package를 만들 이득은 작다.

부모 Guard projection만 로드하는 명확한 생성 경로가 설계되면, 필요한 parent identity/owner/venue/status만
갖는 작은 값 계약으로 좁히는 대안을 비교한다. constructor 인자 축소만을 목적으로 인증된 capability처럼
보이는 타입을 추가하지 않는다. 어느 방식이든 snapshot은 권한 증명이 아니다. 같은 쓰기 Tx에서 현재 parent·
소유권·tombstone을 lock 아래 재검증하고 모든 관련 writer가 동일한 잠금 순서를 따라야 한다.

## Lifecycle·삭제·Generation

아래 표는 **현재 구현 대조**다. Archive 관련 미확정 의미를 채택하지 않는다.

| 상태/행동 | Core 관측 | Go 관측·후속 설계 |
|---|---|---|
| Account ACTIVE 조회/Book 생성 | 허용 | 현재 조회·생성 모델 허용; 실제 생성 command/Guard 미구현 |
| Account ARCHIVED metadata 조회 | 허용 | 조회 허용. Book 조회와 같은 정책이라고 확대하지 않음 |
| Book ARCHIVED 또는 parent ARCHIVED 조회 | non-ACTIVE를 RESOURCE_DELETED 처리 | ErrArchived→Unavailable로 보류. ADR-074의 metadata 허용은 DRAFT |
| ARCHIVED 아래 새 Book 생성 | 거절 | Domain.New 거절 유지 방향 |
| Account 삭제 요청 | ACTIVE/ARCHIVED→DELETION_PENDING | 현재 Go 해당 업무 전이/command 미구현 |
| Book 삭제 요청 | ACTIVE parent + ACTIVE Book에서만 접수 | archived Book/parent의 삭제 허용 범위는 context 검토 필요 |
| DELETION_PENDING/DELETION_FAILED | 정상 접근 차단 | 실패를 ACTIVE 복구로 해석하지 않음; 실제 purge/checkpoint 재시도는 별도 |

현재 코드의 구조 검증은 ACTIVE/ARCHIVED의 generation=0, DELETION_PENDING/DELETION_FAILED의 generation>0다.
이는 **현재 Account/Book scope 규칙**이다. Raw Artifact generation이나 sourceDeletionGeneration까지 같은
값·전이로 취급하지 않는다. 원시 파일만 삭제하면 기존 Ledger/Analysis와 Book 전체 접근은 보존한다.
미래 lifecycle/재활성화가 필요하면 정본·상태 검증·저장 계약을 함께 리뷰한다.

삭제 요청은 Root 상태 변경만으로 완료되지 않는다. 짧은 Tx에 Guard 차단·generation/tombstone·request·
정확한 count/checklist·Analysis 차단을 함께 저장하고 Workflow가 후속 purge를 재개한다.
Root에 존재하지 않는 DELETED/COMPLETED enum을 편의상 추가하지 않는다. DeletionRequest의 완료와
purge 뒤 Root row 부재/tombstone은 서로 다른 표현이다. 재시도는 같은 삭제 의도와 차단을 보존한다.

## 이름·시간대·metadata 권장안

| 검토 항목 | 현재 차이 | 권장안과 확정 조건 |
|---|---|---|
| 이름 길이 | Kotlin UTF-16 unit, Go rune, 공개 schema 1~100·DB VARCHAR(100) | Go rune 기준을 권장. 보충 평면 문자와 결합 문자 경계의 Core/Go 차이를 호환성 검토에 기록 |
| 공백·정규화 | 현재 non-empty이며 trim/Unicode 정규화 없음 | 원문 보존. 공백만 있는 이름을 새로 금지하거나 NFC/대소문자 변환하지 않음 |
| UTF-8/NUL | Go는 invalid UTF-8/NUL 거절. NUL은 현 PostgreSQL text 경로에 저장 불가 | 거절 방향 유지. wire 검증과 기존 input error mapping을 상세화하며 새 공개 오류 code는 발명하지 않음 |
| IANA catalog | Core JDK 목록과 Go SDK 고정 598개 목록이 다를 수 있음 | 고정 catalog를 명시 관리하는 방향 유지. 기존 값·JDK/Compute 이름/alias의 실제 집합 대조 전 호환성 완료로 표시하지 않음 |
| alias/계산 | 이름 검증과 DST/offset rule은 별개 | 원문 alias 보존. 이름 catalog가 Compute tzdb rule/version 검증을 대체하지 않음 |
| metadata precision | Go nanos 보존, Core V1 TIMESTAMPTZ·helper의 +500ns→microsecond 처리 확인 | [저장 검토안](account-book-storage/README.md)에서 이전 truncate 제안을 수정해 Core와 동일한 반올림 후 pin을 우선 권장. 실제 target/범위·응답 왕복 검증 후 확정 |
| intra-object 순서 | Core/Go 모두 updatedAt>=createdAt | 유지. Go Time 비교는 Equal/Before/After, zero·범위 밖 값 거절 |
| parent와 생성 시각 순서 | Go Book.New만 now>=parent.createdAt 요구. 정본/Core에 해당 조건 없음 | 후속 코드 수정 후보로 제거 권장. 다른 host clock skew를 owner/parent 위반으로 판단하지 않음 |

마지막 시각 조건을 제거해도 parent 존재·ACTIVE/owner 일치·현재 Guard는 그대로 검사한다.
시각은 업무 순서를 보조하고 parent lock/Tx/ID/FK가 관계를 보장한다. 단순 시각 비교가 그 증명이 아니다.
microsecond 안은 metadata에 한정한다. 원본 거래 timestamp·canonical bytes·hash·고정 deadline에는 적용하지 않는다.
idempotency fingerprint에 이름/zone 원문 대신 정규화한 값을 새로 넣지 않는다.

## 오류·공통화·패키지 권장안

Domain은 error를 반환하며 SQL/HTTP status·공개 메시지·PII/원문 값·context cancellation을 소유하지 않는다.
New의 입력 실패와 Restore의 저장 이상을 발생 경로로 구분한다. 내부 New에서 validate 오류를 입력 의미로
바꾸는 경우와 Store에서 Restore 실패를 invariant/dependency 문제로 변환하는 경우를 각각 정의한다.
errors.Is/As와 공개 mapping은 [24번](../architecture/24-error-contracts.md)의 기준을 따른다.

현재 Account와 Book은 작은 `lifecycle` package의 Status·Validate·공통 오류를 함께 쓴다. 두 모델의 상태 값과 삭제 세대 규칙이
같아 Account package에서 분리한 것이며 오류 값과 의미는 바꾸지 않았다. **권장안은 Book의 입력/복원/전이 오류를 Book이
소유하도록 좁히고**, 같은 sentinel identity가 필요한 공통 의미만 실제 Application 소비 지점에서 비교하는 것이다.
status 문자열이 같다고 조회/삭제 정책까지 공통 validator로 합치지 않는다. `lifecycle`에는
두 모델에서 의미가 같은 규칙만 두고 한쪽 정책이 달라지면 해당 모델로 옮긴다. 현 단계에서 BaseError/공통 giant enum은 없다.

Account/Book별 package와 두 모델이 실제 공유하는 displayname 검증을 유지한다. 하나의 모델은 읽기 가능한
크기면 account.go/book.go에 두고, 책임이 커졌을 때 lifecycle.go/publication.go 등 행동별 파일로 나눈다.
파일 수 기준으로 한 메서드당 package·model/utils/common 하위 폴더를 만들지 않는다.
공통 BaseAggregate/Entity/Repository/Service·필수 Use Case interface·event queue는 선제 추가하지 않는다.
DB 전파가 필요한 이벤트가 생기면 private 합성과 committed Outbox를 함께 설계한다.

## 기존 코드 수정 후보와 후속 산출물

| 항목 | 이번 권장안/후속 작업 | 현재 상태 |
|---|---|---|
| Book.New parent 인자 | 기존 방식 우선 유지. 실제 Store/Guard 소비 확정 시 축소 여부 재평가 | 코드 변경 없음 |
| parent createdAt 비교 | 정본에 없는 추가 시간 조건 제거 검토 | 코드 변경 없음 |
| Book 오류의 Account 종속 | Book 소유 오류와 경계 mapping 상세화 | 코드 변경 없음 |
| 이름/zone/metadata | 위 표의 호환성 사례·target precision으로 결정 검증 | 코드·정본 변경 없음 |
| archive 조회/삭제 | ADR-074 및 기존 비대칭을 context에서 함께 검토 | DRAFT 유지, runtime 적용 없음 |
| latest pointers | Go 모델에는 legacy Revision pointer만 있음. Analysis pointer·nullable 조회·PublicationStore 책임 설계 | 필드·API 선제 추가 없음 |
| Book displayName 응답 | context schema/Core response 누락의 필요·호환성 별도 검토 | 새 response 추가 없음 |
| ID 발급 전략 | Snowflake는 확정, 발급 방식/운영 gate는 별도 검토 | allocator/runtime 연결 없음 |

이 카드의 완료는 상세 Domain 검토안 작성이다. archive·공개 DTO·catalog/precision·ID 운영 gate가 해결됐다는
의미가 아니다. [기존 8개 Use Case 카드](account-book-usecases/README.md)에 Command/Query/Result·actor·
현재 Guard·멱등·성공/실패·Tx/잠금·취소·수용 조건 검토안을 작성했다.
이후 public/internal API field mapping·저장/인계 검토로 이어간다.
제품/공개 계약 변경은 context에 먼저 제안하고, 확정 범위와 명시적 단계 전환 뒤에 구현한다.

## 설계 검증 계획

이 절은 **아직 실행하지 않은 후속 검증 계획**이다. 기존 테스트의 통과를 아래 사례 전체의 증적으로 대체하지 않는다.
아래 항목은 Go 상세 사례 후보이며 새로운 context Acceptance ID를 채택한 것이 아니다.

| 경계 | 필요한 사례·기대 결과 | 추적 근거 |
|---|---|---|
| identity/parent | 다른 owner·venue·parent ID 결합 거절, 부모 상태가 생성 직전 변경되면 같은 lock/Tx에서 거절 | TR-I01/02, TR-ACC-AUTH-002 |
| New/Restore | zero/nil·음수 version·알 수 없는 상태·generation 불일치 거절, 저장 identity/시각/참조 보존 | Domain 카드, 기존 모델 테스트와 추가 차이 검토 |
| mutation/alias | 실패 시 원본 유지, 반환 pointer 변경이 내부에 영향 없음, no-op이 Guard 우회/시각 변경하지 않음 | 21/23번 내부 규약 |
| 문자열 | 100/101 rune, 보충 평면·결합 문자·공백·NUL·invalid UTF-8와 fingerprint 원문 보존 | public min/max, Core/Go 차이 |
| zone/legacy | JDK/Go/Compute catalog와 실제 저장 이름 대조, alias 재작성 없음, 미지원 복원 명시 실패 | TR-I06, timezone pin |
| 시간/저장 | metadata DB 왕복·동일 응답/replay, parent clock skew, client precision 손실/버전 오인 없음 | 25번, 실제 column 조사 필요 |
| 삭제/조회 | Account/Book subtree 격리, 삭제 commit 뒤 stale 공개 차단, raw-only는 기존 결과 보존 | TR-ACC-DELETE-003/006/007, TR-I14/15/16 |
| version/Tx | Insert 0·Update CAS/+1, 실패/UNKNOWN 성공 오인 없음, 동시 pointer 변경 덮어쓰기 없음 | 23번/ADR-0001, 실제 소비자 확정 후 |

## 근거와 읽기 순서

- [context Domain](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/DOMAIN.md),
  [제품 Account/Book](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW.md),
  [논리 저장 계약](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_PERSISTENCE.md)
- [context 서비스 경계](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_SERVICE_BOUNDARY.md),
  [공개 schema](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/openapi/core-api.yaml),
  [Acceptance](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_ACCEPTANCE.md),
  [archive 조회 DRAFT](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_OWNER_QUERY_CONTRACT_DRAFT.md)
- [Core Account](https://github.com/refinvest-dev/core-api/blob/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/TradingAccount.kt),
  [Core Book](https://github.com/refinvest-dev/core-api/blob/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/TradingBook.kt)
- [현재 Go 모델 설명](../architecture/27-account-book-models.md),
  [실제 Account](../../internal/modules/tradingrecord/internal/domain/account/account.go),
  [실제 Book](../../internal/modules/tradingrecord/internal/domain/book/book.go),
  [현재 구현 상태](../../engineering/IMPLEMENTATION_STATUS.md)
