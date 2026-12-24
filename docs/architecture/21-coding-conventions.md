# 계층별 코드 작성 규칙과 공통화

상태: Go 구현·리뷰 기준. 제품 불변식과 wire는 context 정본을 따른다. 이 문서의 내부 메서드 이름은
Go 코드 규칙이며 새 API·이벤트·DDL·archive 정책을 채택하지 않는다. 실제 예제는 [recipes](07-recipes.md),
패키지 분리는 [22번](22-package-organization.md)을 함께 읽는다.

오류/메시지는 [24번](24-error-contracts.md), 시간/NULL/값은 [25번](25-time-values-null.md),
테스트/표준 예제·문서 상태는 [26번](26-test-reference-docs.md)을 따른다. [현재 구현 상태](../../engineering/IMPLEMENTATION_STATUS.md)는
규약의 채택과 실제 구현·검증 완료를 구분한다.

## 읽는 순서와 가독성

Aggregate를 정의하는 파일은 `package`·`import` 다음에 핵심 Aggregate struct를 먼저 둔다.
그 뒤 보조 입력/복원 타입·오류, New/Restore, 공개 업무 행동/조회, private 검증/helper가 읽히도록 배치한다.
주요 상태를 이해하기 위해 보조 Snapshot/Params와 helper를 먼저 훑어야 하는 배치를 피한다.
Aggregate의 의미 있는 필드는 각각 식별하기 쉽게 선언하며 긴 필드 나열로 큰 정렬 공백을 만들지 않는다.

이 순서는 프로젝트의 기본 가독성 기준이며 Go 컴파일 조건은 아니다. 모든 계층/파일을 같은 선언 목록으로
맞추거나 선언마다 파일을 생성하지 않는다. 각 파일의 중심 타입·주요 실행 흐름·보조 구현이 구분되게 한다.

- Use Case는 입력·권한 확인 → 현재 상태/멱등 판단 → 변경/저장 → commit 이후 결과 흐름이 읽혀야 한다.
- 오류는 early return으로 처리하고, 정상 경로를 불필요한 중첩·과도한 helper 왕복으로 가리지 않는다.
- 업무 변수는 역할을 표현한다. 생성 중/저장 후/기존 객체가 함께 나오면 newAccount/storedAccount/existingAccount처럼 구분한다.
- 여러 번 참조하거나 범위가 긴 값은 cmd/ownerID/requestFingerprint처럼 의미를 드러낸다. 짧은 receiver·loop의 a/s/i, 관례적인 ctx/err까지 긴 이름으로 바꾸지 않는다.
- 주석은 이유·불변식·수명/원자 경계를 설명한다. 이름으로 읽히는 동작을 그대로 반복하지 않는다.
- gofmt를 적용하되, 자동 정렬만으로 이름·응집도·실행 흐름의 가독성이 해결됐다고 보지 않는다.

## 줄바꿈과 의미 단위

**확정된 프로젝트 작성/리뷰 기준**이다. gofmt의 들여쓰기·정렬을 유지하면서 사람이 읽는 실행 단계와 값의 묶음을 드러낸다.
이 기준은 새 코드와 수정하는 주변 코드부터 적용한다. 기존 전체 파일 재배치·새 lint 도입·모든 예제의 형식 일괄 변경을 요구하지 않는다.
아래의 수치와 배치 선택은 Go 언어의 강제 규칙이 아니며, 빈 줄/행 길이의 자동 CI 검사가 이미 있다는 뜻도 아니다.

### 빈 줄은 의미가 바뀔 때 한 개

- 입력 검증 → 권한 확인 → 상태/멱등 판단 → 조회/변경 → 결과 조립처럼 실행 목적이 바뀌는 곳을 빈 줄 한 개로 구분한다.
  이 순서를 모든 함수의 고정 블록으로 강제하지 않는다. 작은 함수는 하나의 묶음만 있어도 된다.
- 한 호출과 바로 뒤 오류 검사는 붙인다. 자원을 얻는 호출·오류 검사·즉시 등록할 defer도 같은 정리 단위로 둔다.
  빈 줄을 넣기 위해 defer를 뒤로 미루지 않는다.
- 같은 목적의 guard clause·연속된 선언/계산/검증은 함께 둔다. owner와 pagination처럼 목적이 달라지면 분리한다.
  모든 if·문장·닫는 중괄호·return 앞뒤에 빈 줄을 기계적으로 넣지 않는다.
- 생성/초기화한 값과 첫 사용은 같은 의미 단위 안에서 가까이 둔다. 선언을 함수 맨 위에 모두 모으지 않는다.
  반환 값 조립과 그 값을 반환하는 return은 함께 둘 수 있다.
- 함수·타입 선언 사이는 빈 줄 한 개를 기본으로 한다. doc comment와 대상 선언 사이에는 빈 줄을 넣지 않는다.
  struct 필드 사이는 실제 의미 그룹이 있을 때만 나누며 필드마다 빈 줄을 넣지 않는다.

다음은 기존 ListAccounts callback의 흐름을 바탕으로 한 **배치 설명용 발췌**다.
전체 함수·import·주변 값은 생략했다. 이 문서 반영만으로 현재 실행 코드를 재배치하거나 helper/API를 추가한 것은 아니다.

```go
snapshot, err := reader.ListAccounts(ctx, owner, offset, request.Size)
if err != nil {
	return err
}

items, err := accountListItems(snapshot, owner, offset, request.Size)
if err != nil {
	return err
}

result = query.AccountPage{
	Items: items,
	Page:  request.Page,
	Size:  request.Size,
	Total: snapshot.Total,
}
return nil
```

짧은 Reader 호출은 한 줄로 유지했고, 조회·반환 값 검증·결과 조립은 서로 구분했다.
literal은 주요 필드를 세로로 읽을 수 있게 펼쳤다. 단순한 두 필드 literal까지 항상 여러 줄로 만들 필요는 없다.

### 긴 조건식·literal·호출

- 서로 다른 검증 목적을 긴 if 하나에 합치지 않는다. 목적별 if로 나누고, 재사용/독립 의미가 있는 경우 작은 검증 함수를 고려한다.
  줄 수를 줄이거나 빈 줄 규칙을 맞추려는 이유만으로 helper/interface를 만들지 않는다.
- 같은 목적의 조건식이 길면 비교 단위로 줄을 나눈다. Go의 세미콜론 삽입을 고려해 `||`·`&&`는 앞줄 끝에 둔다.
  조건을 나누거나 helper로 옮길 때 short-circuit 평가 순서·부작용·오류 우선순위를 보존한다.
  nil/size 검사를 뒤로 옮겨 dereference/division이 먼저 실행되게 만들지 않는다.
- 긴 struct literal·함수 인자·signature는 중요한 필드/인자 또는 응집된 그룹이 보이도록 여러 줄로 나눈다.
  multiline 인자/필드의 trailing comma와 `{` 배치는 Go 문법을 지키고 최종 gofmt를 적용한다.
- 짧고 한 번에 읽히는 호출은 유지한다. 인자가 있다는 이유만으로 모두 한 줄에 하나씩 펼치지 않는다.
  callback의 실행 흐름·오류/정리가 한 줄에 압축되면 본문을 여러 줄로 펼친다.
- **약 100~120자는 검토 신호**다. 절대 상한·byte 제한이나 무조건 실패하는 lint 규칙이 아니다.
  긴 import 경로·URL·문자열을 억지로 분할하거나 이름을 불명확하게 줄이지 않는다.

아래는 같은 identity/metadata 검증 묶음의 줄 배치만 발췌한 예다. 실제 전체 검증을 이 세 조건으로 줄이라는 뜻이 아니다.

```go
if view.ID != strconv.FormatInt(int64(item.Scope.ID), 10) ||
	view.Venue != item.Scope.Venue ||
	view.Status != string(item.Scope.Status) {
	return query.ErrUnavailable
}

return nil
```

### SQL·테스트·적용 범위

- gofmt는 raw string 안의 SQL을 읽기 좋은 query 형태로 재배치하지 않는다. SQL은 CTE 사이, SELECT/FROM/WHERE/JOIN,
  조건·정렬/페이지 경계를 드러낸다. Go 호출·인자·scan과 SQL 사이의 대응도 리뷰한다.
- JSON/NDJSON·hash/서명 입력·외부 payload 등 **원문 bytes에 의미가 있는 문자열은 가독성을 이유로 개행을 바꾸지 않는다.**
  SQL/raw string 자체 변경도 일반 Go 공백 변경과 구분하고 해당 의미/계약 검증 범위를 판단한다.
- 테스트도 준비 → 실행 → 검증의 전환을 빈 줄로 구분한다. 고정된 세 블록이나 Given/When/Then 주석을 모두에게 강제하지 않는다.
  table case의 관련 필드는 함께 두고, 긴 case/fixture/조건은 의미별로 펼친다. 자세한 검증 범위는 [26번](26-test-reference-docs.md)을 따른다.
- 빈 줄과 짧은 주석으로도 주요 실행 흐름이 잘 읽히지 않으면 함수의 책임·중첩·이름을 함께 검토한다.
  형식을 위해 오류 처리·검증 순서·수명 경계를 바꾸지 않는다.
- 기존 코드 전체의 일괄 재배치는 별도 refactor 범위로 잡는다. 실제 적용 범위의 diff와 gofmt를 확인하고,
  공백만 바뀌었는지 조건/추출·raw string 의미도 바뀌었는지에 따라 필요한 검사를 수행한다.

근거: [Effective Go — Formatting](https://go.dev/doc/effective_go#formatting),
[gofmt](https://pkg.go.dev/cmd/gofmt), [Go Specification — Semicolons](https://go.dev/ref/spec#Semicolons).
gofmt/언어 구문과 이 문서의 의미 단위·줄 길이 검토 기준을 구분한다.

## Go 이름 표기와 import 별칭

| 대상 | 기본 표기 | 예 |
|---|---|---|
| 비공개 변수·필드·함수·상수 | mixedCaps | ownerID, requestTimeout, maxBodyBytes |
| 공개 타입·함수·필드·상수 | MixedCaps | Account, New, OwnerID, MaxBodyBytes |
| package/기본 import 이름 | 짧은 소문자 | account, ownerquery |
| 필요한 import 별칭 | 짧고 역할이 분명한 소문자 | accountapp, postgresaccount |
| 이 프로젝트의 파일명 | 소문자·필요한 단어 구분은 underscore | account_wiring.go, create_test.go |

ID/HTTP/URL 같은 약어는 OwnerID, ownerID, HTTPClient, requestURL처럼 일관되게 쓴다.
비공개 이름의 첫 단어인 약어는 httpClient/urlValue처럼 전체 소문자로 시작한다.
OwnerId/HttpClient처럼 약어의 대문자를 임의로 섞지 않는다. Go 상수를 무조건 MAX_BODY_BYTES로 쓰지 않는다.
Go 식별자에는 snake_case를 기본으로 쓰지 않으며 kebab-case의 `-`는 식별자에 사용할 수 없다.
SQL column·JSON key·환경변수·URL·Git branch는 각 외부 계약/규칙을 따르며 Go 이름으로 일괄 변환하지 않는다.

기본 package 이름이 명확하고 충돌이 없으면 불필요한 import 별칭을 붙이지 않는다. 같은 이름의 여러
package를 함께 쓰거나 출처가 혼동될 때 필요한 alias를 쓴다. domainaccount 같은 import 별칭은 객체 변수가 아니다.
`account.New`는 package 함수 호출이고 `newAccount`는 그 결과 객체다. 객체 변수로 import 이름을 가려
뒤의 코드가 package인지 값인지 혼동되게 하지 않는다. Application package와 imported Domain package의
이름이 같다는 사실만으로 별칭이 문법적으로 필수인 것은 아니다.

근거: [Effective Go — MixedCaps](https://go.dev/doc/effective_go#mixed-caps),
[Code Review Comments — Initialisms](https://go.dev/wiki/CodeReviewComments#initialisms),
[Variable Names](https://go.dev/wiki/CodeReviewComments#variable-names).
선언 순서·파일명·실제 변수 선택은 이 프로젝트의 가독성 기준이다.

## 이름: New, Create, Restore

| 목적 | 기본 이름 | 예 |
|---|---|---|
| 메모리의 유효한 객체 조립 | New / New타입 | book.New, postgres.NewReader, NewCreateService |
| 신규 업무 수행·저장·멱등 접수 | Create / Execute | CreateBook Use Case, CreateCommand, service.Execute |
| 저장된 상태 재구성 | Restore | book.Restore(snapshot) |
| 외부 문자열 해석 | Parse / New값타입 | ParseID, NewName |
| 리소스 열기·수명 시작 | Open / Start / Run | OpenPool, Run(ctx) |

Go에 constructor 키워드는 없다. New는 일반 함수이며 생성자만으로 객체 생성을 강제하지 못한다.
대표 타입 하나인 package에서는 book.New를 기본으로 하고, 생성 대상이 여러 개면 NewRunner처럼
구별한다. Create가 잘못된 Go 이름인 것은 아니다. os.Create처럼 외부 리소스 생성에 적합하다.
이 저장소는 domain constructor의 New와 application의 Create를 구분해 I/O·업무 효과를 읽기 쉽게 한다.

Domain constructor는 DB/HTTP/ID 생성/현재 시각 조회를 하지 않는다. ID와 시각은 application이 주입된
능력에서 얻어 명시적으로 전달한다. 의존성 생성자는 객체 연결·설정 검사만 하고 goroutine을 시작하지 않는다.
명시적인 DB Open 같은 자원 획득 함수는 bootstrap이 호출하고 실패 시 이미 연 자원을 정리한다.

## Aggregate ID: Snowflake

**결정: Go가 신규 생성하는 Aggregate Root의 고유 ID는 Snowflake를 사용한다.** TradingRecord와
Analysis에 동일하게 적용한다. 기존 Account/Book의 canonical positive int64·외부 decimal string
표현을 유지한다. generator 구현/운영 배포가 완료됐다는 뜻은 아니다.

- Domain은 소유 Aggregate의 typed ID와 유효성만 담당하고 Snowflake 알고리즘을 import하지 않는다.
- Application이 필요한 작은 ID 생성 능력/함수를 주입받아 ID를 얻고 New에 명시적으로 전달한다.
- platform/identity는 공통 생성 알고리즘을, 해당 outbound identity adapter는 domain ID 변환을 담당한다.
  실제 쓰기 소비자가 생길 때 구현하며 generator/빈 port를 선제 생성하지 않는다.
- Core 구현의 호환 기준은 epoch `2024-01-01T00:00:00Z`, node 10 bits, sequence 12 bits다.
  DB/기존 source와 대조해 포팅하고 Go의 단순 int 변환이나 float64를 거치지 않는다.
- 독립 generator의 node ID 중복을 막는다. 같은 process에서 같은 node ID를 사용하는 모듈들은 하나의
  generator를 공유한다. API/Worker·여러 인스턴스의 할당/배타성·재기동 시 재사용 안전성을 별도 검증한다.
- 시계 역행·sequence 소진을 임의의 UUID/랜덤 ID fallback으로 처리하지 않는다. 제한된 대기/오류 정책과
  중단 가능성을 검증하며 무제한 spin을 기본으로 하지 않는다. DB unique constraint도 최종 방어로 유지한다.
- Restore/재전송/재처리 lineage는 기존 identity를 보존한다. 같은 logical operation의 retry에서 새 ID로
  중복 접수하지 않으며 durable idempotency pin과 맞춘다. 새 Aggregate 생성은 별도 identity를 갖는다.

**기존 UUID와 인계**: Core의 LedgerRevision 등에는 UUID 기반 identity와 UUID FK가 존재한다.
Snowflake 생성 정책을 이유로 기존 값을 재발급·캐스팅하거나 기존 Aggregate 타입을 모두 int64로
치환하지 않는다. 해당 Aggregate의 legacy read/Restore 표현·새 ID 저장 column·FK/checkpoint·wire/
hash/lineage와 실제 데이터 인계를 먼저 대조하고 별도 migration/계약 검토를 수행한다. 이 문서만으로
기존 UUID 저장 컬럼에 Snowflake를 쓸 수 있다고 가정하지 않는다. baseline 보류도 유지한다.

Compute job ID·attempt/lease token·ACK 식별자·hash·canonical record identity·외부 vendor ID는 각각의
계약을 따른다. 이 결정은 모든 문자열 식별자를 Snowflake로 교체하는 규칙이 아니다. 하위 Entity ID도
기존 계약/실제 생성 책임을 따르며 Aggregate 정책만으로 일괄 변경하지 않는다. Domain의 typed ID는
생성 알고리즘을 표현하는 공통 SnowflakeID 타입의 alias로 통합하지 않는다.

Core source 기준:
[SnowflakeIdGenerator](https://github.com/refinvest-dev/core-api/blob/272b6b90bb1136ad598ab8eb8f70ec8aa6228c6b/shared/infrastructure/src/main/kotlin/com/refinvest/core/shared/infrastructure/id/SnowflakeIdGenerator.kt).

## Domain: 불변식과 수정 경계

상태를 가진 mutable Aggregate의 기본 형식은 private field + New + Restore + 업무 전이 메서드 +
private validate다. 작은 immutable VO는 자기 constructor/parser에서 검증한다. read-only projection에
쓰기 Aggregate 형식을 강제하지 않는다. 현재 Book.Scope는 접근 정책 projection이고 완전한 Book은 아니다.

| 경계 | 검사 | 실패 처리 |
|---|---|---|
| New | 새 입력 + 초기 상태 불변식 | nil,error, 외부 효과 없음 |
| Restore | 저장 상태의 구조·관계·허용 상태/버전 | nil,error; 신규 이벤트·default·새 ID를 생성하지 않음 |
| 업무 전이 | 현재 유효성 + 전이 전제 + 변경 후 불변식 | error; 기존 상태·이벤트 큐를 변경하지 않음 |
| 저장용 Snapshot 또는 ValidateForSave | zero value/불변식·저장 가능한 상태 | DB 실행 전 거절 |
| getter | 유효 receiver의 필요한 값만 반환 | 소유권·Guard 검사를 대신하지 않음 |

validate는 **그 객체가 가진 상태의 순수 불변식**을 담당한다. parent owner/현재 삭제 Guard/중복 key/
lease/fresh version처럼 DB 권위가 필요한 검사는 application과 원자 persistence capability가 담당한다.
DB 존재 여부를 확인하는 validate나 Domain의 Validate(ctx,repository)는 만들지 않는다.

외부 package가 저장 검증을 해야 하면 Snapshot() (Snapshot,error) 또는 실제 필요한 ValidateForSave를
노출한다. private validate를 호출할 공통 인터페이스를 억지로 만들지 않는다. Go의 unexported 메서드는
선언 package에 속하므로 각 domain package의 validate를 범용 validator로 묶는 전제가 성립하지 않는다.

불변식은 New/Restore/전이/저장 경계에서 공유한다. 대형 Ledger/Result를 매번 전체 순회하는 validate를
만들지는 않는다. 작은 metadata 검증과 검증된 bounded chunk·manifest/hash·publication capability로
나누고, 저장 시 검증된 전체 의미를 보존한다. 검증 횟수를 줄이려고 Restore를 무검증으로 만들지 않는다.

## Aggregate 내부 표현과 Snapshot

상태를 가진 Aggregate는 자기 private field를 직접 선언하는 것을 기본으로 한다. `state Snapshot` 재사용을
표준으로 삼지 않는다. 내부 표현과 복원/저장 경계 표현을 분리하며 두 표현 사이의 명시적인 매핑을 수용한다.
Account/Book은 이 형식을 사용하고 New/Restore/업무 전이의 기존 불변식과 오류 의미를 유지한다.

Snapshot은 필요한 경우에만 도입하는 detached domain 값이다. 모든 Aggregate/VO/projection의 필수 형식이나
Go/DDD의 표준 타입이 아니며 Event Sourcing snapshot·SQL row·HTTP DTO와 동일시하지 않는다.
Restore 입력과 저장 출력이 실제로 같은 의미면 같은 Snapshot을 사용할 수 있다. 형식만 맞추려고
동일한 Snapshot/RestoreParams 타입을 중복 생성하거나 모든 필드에 getter를 추가하지 않는다.

## Getter, Setter, Snapshot

- getter는 ID(), Name(), CreatedAt()처럼 이름 짓는다. GetID/GetName을 일괄 생성하지 않는다.
- Aggregate의 field는 기본 비공개다. 외부에 필요한 getter만 만들고 모든 필드에 대응 getter를 만들지 않는다.
- SetStatus/SetOwner/SetGeneration/SetLatestRevision 같은 임의 변경은 금지한다. Rename, RequestDeletion,
  Publish 등 정본 업무 행위와 전제·expected 값으로 변경한다. 예제 Rename은 새 제품 endpoint가 아니다.
- 단순 기술 설정의 SetDeadline처럼 의미가 명확한 setter까지 언어 차원에서 금지하는 것은 아니다.
- slice/map/[]byte와 그 안의 pointer·중첩 참조는 필요한 깊이까지 복사한다. slices.Clone 하나가 깊은 복사라는
  가정을 하지 않는다. mutable 내부 Entity pointer를 getter로 반환하지 않는다.
- Snapshot은 저장을 위한 domain 값이다. SQL row/JSON DTO는 adapter가 별도 소유한다. Snapshot을 바꾸어도
  원 Aggregate가 바뀌지 않아야 하고, 수정한 Snapshot을 Restore할 때 불변식을 다시 확인한다.
- Aggregate의 값 복사를 허용하는 Go 언어 특성을 고려해 pointer로 주고받고 한 Use Case/Tx가 변경을 소유한다.
  구조체를 복사해 candidate를 만들 때도 내부 참조의 alias를 확인한다.

실패한 변경이 객체를 손상시키지 않게 검증된 VO를 먼저 만들거나, 필요한 깊이로 복사한 candidate를
검증한 뒤 반영한다. 상태 변경 후 validate 실패 시 원상 복구하는 패턴은 중첩 참조/이벤트에서 빠뜨리기 쉽다.
Restore는 현재 신규 접수 정책을 과거 불변 입력에 덮어쓰지 않는다. version별 복원/호환성 정책이 필요하면
context 정본에 따라 명시적인 버전 decoder와 restore 경계를 둔다.

## 저장 Port와 생성·복원의 연결

[23번](23-reader-store-contracts.md)의 Reader는 조회 projection을, Store는 변경을 위한 Aggregate
복원과 Insert/Update를 소유한다. Store.LoadByID는 mapper→Restore로 연결하고 Save 하나가 신규/기존을
추정하게 하지 않는다. Update의 newVersion도 Tx commit 전에는 확정 성공이 아니다. Book ID 등 initialism은
ByID로 표기하고 optional Find와 required Load/Get의 부재 의미를 구분한다.

## Kotlin AggregateRoot를 Go에 적용하는 판단

Kotlin 예제의 ID·동등성·이벤트 버퍼 책임은 검토할 가치가 있다. Go는 클래스 상속/abstract/protected
메서드를 제공하지 않는다. struct embedding은 메서드를 승격하며 virtual override/template method와 다르다.
Base.Validate가 바깥 Book.validate를 자동 호출한다고 가정하면 안 된다.

| 공통 후보 | 기본 판단 | 도입할 근거 |
|---|---|---|
| BaseAggregate[ID], BaseEntity, Serializable ID 제약 | 도입하지 않음 | domain마다 ID·상태·동등성 의미가 다름. DB/JSON 직렬화는 adapter 책임 |
| Aggregate interface에 ID/Validate/Events 전부 강제 | 도입하지 않음 | 실제 소비자가 요구하는 작은 메서드 집합만 interface로 정의 |
| DomainEvent 버퍼 | 이벤트 소비자가 있을 때 해당 Aggregate에 구현 | 동일한 ownership·clear 규칙이 반복되면 작은 private helper로 합성 |
| 공통 상태 전이 engine/범용 SetStatus | 도입하지 않음 | 정본별 다른 전이/Guard·generation을 보존해야 함 |
| BaseService/BaseRepository/BaseController | 도입하지 않음 | 실제 반복되는 기술 동작은 작은 함수/명시 필드로 조합 |

ID는 소유 Aggregate의 정의 타입으로 두고 persistence/JSON 직렬화 제약을 공통 Identifier interface에
묶지 않는다. identity 비교는 같은 종류의 typed ID로 하고 pointer 주소나 전체 struct==를 Entity 동등성으로
가정하지 않는다. Snapshot/VO의 값 동등성과 Entity identity는 별개다. New에서 이미 ID를 부여하므로
ID==0 여부만으로 DB 신규/기존을 판단하는 공통 IsNew도 만들지 않는다.

이벤트 버퍼를 공통화하더라도 `pending eventBuffer[BookEvent]`처럼 **이름 있는 private 필드**를 우선한다.
anonymous embedding으로 외부가 AddEvent/Clear를 호출할 수 있게 공개 표면을 넓히지 않는다. helper는
도메인 상태를 수정하거나 검증하지 않고 큐의 복사/보관만 담당한다. 공유 필요가 확인되기 전 platform이나
새 shared/kernel에 올리지 않는다. 다른 package가 실제 공유하면 helper의 메서드는 필요한 범위로
export하되 Aggregate의 이름 있는 private 필드 뒤에 숨긴다. generic Buffer[T]/Page[T]도 실제 동일한
의미의 반복이 있을 때 검토할 수 있으며 generics 자체를 금지하는 규칙은 아니다. platform은 업무 event
schema를 소유하지 않는다.

## Domain Event와 영속 발행

Domain Event는 필수 기반 기능이 아니다. 실제 후속 소비·감사·Outbox 요구가 있는 행위에만 둔다.
메모리 이벤트가 PostgreSQL Outbox/Compute ACK Outbox/외부 integration event와 자동으로 같아지지 않는다.
새 wire/event hash·retention은 별도 정본 계약이며 Domain에 broker/HTTP 호출을 넣지 않는다.

1. New/전이에서 필요한 이벤트를 기록한다. Restore에는 pending event를 복원하지 않는다.
2. PendingEvents는 값 복사를 반환한다. 이벤트에 mutable payload가 있으면 깊이 복사하거나 immutable 값을 쓴다.
3. application은 같은 Tx에서 Aggregate 저장과 필요한 durable outbox 저장을 수행한다. 저장소는 자기 모듈 소유다.
4. commit이 확정되면 그때 메모리 큐를 비우거나 해당 Aggregate instance를 폐기한다. dispatcher는 committed row만 읽는다.
5. rollback 때 변경한 Aggregate를 재사용하지 않는다. 재시도는 영속 상태를 재조회해 새 객체로 시작한다.
6. commit UNKNOWN이면 메모리 이벤트를 전송하지 않고 idempotency/outbox 영속 상태를 재조회한다.

Kotlin clearDomainEvents처럼 반환과 clear를 합치는 DrainEvents도 가능하지만, commit 전 drain 후 실패한
instance를 재사용하면 이벤트를 잃을 수 있다. 초기 기본은 PendingEvents 복사 + 확정 commit 후 Clear/폐기다.
반복 가능한 DB-only callback에서도 메모리 큐나 외부 전송을 중복시키지 않는다. ACK Outbox는 계속 각 모듈이
결과 disposition과 같은 commit에 기록한다. 범용 event bus로 대체하지 않는다.

## Application의 Tx 이름과 읽기 단위

업무 orchestration과 Tx 경계는 Application이 소유한다. 같은 실제 Tx의 Store 바인딩은 composition,
Begin/Commit/Rollback·취소/panic/cleanup은 platform Runner, SQL은 Adapter의 책임이다.
Application에 주입하는 함수가 실제 Tx를 실행하면 `withTx`로 이름을 드러낸다. platform의 Runner.Run이나
일반 작업 실행까지 일괄 rename하지 않는다. Port/공개 함수 서명을 바꿔야 하는 규칙도 아니다.

Tx 경계는 기본적으로 Execute의 흐름에서 보이게 둔다. 짧은 Load→전이→Update callback은 그대로 읽고,
길어진 신규 접수/replay 분기와 저장 결과 검증은 의미 있는 private 함수로 분리한다. 현재 생성 흐름은
같은 package/파일의 createOrReplay·필요한 validateInserted로 정리했다. helper마다 package/파일/interface를 만들지 않는다.

Tx 참여 helper는 전달받은 Store를 사용하며 자체 Tx·ID 할당·Compute/Storage/provider I/O를 시작하지 않는다.
Application 내부의 명확한 private 함수가 Tx 경계를 소유하는 것도 가능하되 시작/참여 역할을 혼동하지 않는다.
다른 모듈/Workflow는 공개 capability로 참여하며 내부 helper를 직접 import하는 경로를 만들지 않는다.

callback이나 helper의 Result는 commit 전 잠정 값이다. withTx가 성공하기 전 응답/이벤트를 공개하지 않고,
commit/cleanup/UNKNOWN 오류면 zero Result를 반환한다. 결과 반환형 Tx API·annotation/wrapper 자동화·일반 DB retry를
이번 가독성 규칙으로 도입하지 않는다. 현재 callback 밖 result/replayed 보유는 남으며 commit 확인을 명시한다.

리팩터링은 입력/권위·현재 Guard·fingerprint/저장 검증의 순서, 사전/최종 Tx 개수, Tx 밖 준비와
Import의 bounded replay-only/exact miss/cleanup/UNKNOWN 우선순위를 보존한다. operation별 차이를 공통 생성 엔진으로 합치지 않는다.
적용/검증/한계는 [실제 기록](../../engineering/APPLICATION_TX_FLOW_VERIFICATION.md)을 따른다.

## 계층별 최소 형식과 공통화

| 계층 | 기본 형식·검증 | 재사용 가능한 것 | 강제하지 않는 것 |
|---|---|---|---|
| domain | New/Restore/private validate·업무 메서드·필요한 getter | VO·순수 policy·반복 확인된 private event helper | 공통 부모/interface·setter·I/O·이벤트 의무 |
| inbound port/contract | 기능별 Command/Query/Result와 오류 의미 | 실제 공유 DTO·작은 소비자 interface/함수 | 모든 Use Case Execute interface·wire/pgx 타입 |
| application | New 구성→Execute/업무 메서드, 입력·권한·Tx·순서 | 작업별 Tx 함수·주입 Clock/ID 능력 | BaseService·전역 service locator·SDK·자체 goroutine |
| postgres adapter | New/Bind, 명시 Row↔Restore/Snapshot, CAS/Tx/SQL | pool/Runner/Scope·기술 error 분류 | generic CRUD repo·무검증 row→domain·자동 Pool fallback |
| HTTP adapter | New + ServeHTTP/명시 handler, bounded decode→actor→Use Case→wire | body 크기/trace/error JSON 기술 helper | BaseController·body owner 신뢰·handler의 SQL |
| Compute/Storage adapter | 작은 port 구현, DTO/오류 변환, timeout/Close/size 제한 | computehttp/transport·SDK client | 공통 client에 업무 retry/state·무제한 결과 적재 |
| worker adapter | Run(ctx) 또는 한 Tick, claim→Tx 밖 I/O→fresh Tx | lifecycle·timer·bounded concurrency 기술 | BaseWorker가 업무 lease/generation 소유 |
| module/bootstrap | New/Bind·역할별 Start/Run/Close·역순 cleanup | pool/client/logger·기술 config | module handle을 업무에 주입·constructor 자동 worker 시작 |
| config/observability | 입력 해석→검증된 값→역할별 전달 | duration/level parser·안전한 error writer | 업무 코드의 os.Getenv·secret/raw driver error 로깅 |

동일한 wire ErrorResponse나 Page metadata도 정본 schema가 실제 같으면 작은 DTO/helper로 재사용할
수 있다. 서로 다른 page/cursor/optional/null 규칙을 generic BaseResponse/BasePage로 강제하지 않는다.
SQL row/Domain/Command/HTTP DTO를 같은 공통 Model에 합치지 않는다. serializer tag는 wire/row adapter
모델에 두며 domain이 JSON/pgx validator tag에 의존하지 않게 한다.

필수는 **검증 위치·소유권·오류·수명 규약**이다. 모든 구조체에 같은 이름의 메서드를 강제하는 것은 아니다.
생성자의 필수 dependency는 typed nil이 섞이지 않게 composition이 구체 생성 결과를 확인한다. interface==nil
검사만으로 typed nil을 검출했다고 하지 않는다. nil 함수는 생성 시 거절하고 reflection DI는 만들지 않는다.

## 리팩토링 기준

**확정된 프로젝트 작성/리뷰 기준**이다. 기존 코드의 구조를 고칠 때와 새 코드를 작성할 때 함께 적용한다.
이 문서 반영만으로 기존 코드가 이 기준을 충족하거나 리팩토링이 완료됐다는 뜻은 아니다.
다음 세 가지를 우선한다.

1. Execute는 목차처럼 읽혀야 한다.
2. 로직을 다른 함수로 통째로 옮기는 것은 분리가 아니다.
3. 구조 개선과 동작 변경을 섞지 않는다.

### 진행 원칙

- 동작을 바꾸지 않는다. 검증 순서·오류 우선순위·Tx 개수·잠금 순서·Tx 밖 호출 위치를 보존한다.
- 구조 개선과 동작 변경은 PR을 나눈다. 예를 들어 Execute 분리와 상태 전이 검사 추가는 별도 PR이다.
- 기존 테스트는 사례와 기대값을 바꾸지 않고 통과해야 한다. 내부 이름 변경을 따라가는 식별자 수정만 허용한다.
  바꿀 동작을 보호하는 테스트가 없으면 먼저 추가한다.
- 기능 하나씩 진행한다. 여러 기능을 한 번에 일괄 변경하지 않는다.

### Application: Execute와 단계 함수

- Execute에서 입력 해석 → 권한 확인 → 조회/replay 판단 → 변경 → 결과의 순서가 호출 이름으로 보이게 한다.
  해당하지 않는 단계를 형식만 맞추려고 만들지 않는다.
- Execute에는 단계 호출·오류 반환·단계 사이의 분기만 둔다. 필드 비교와 조건 조합은 하위 함수로 내린다.
- private 함수는 업무 단계 하나를 맡고 그 단계를 이름으로 드러낸다. Execute의 본문을 함수 하나로 옮겨
  긴 함수의 위치만 바꾸지 않는다.
- Compute·Storage·ID 발급 같은 외부 호출은 Execute나 바로 아래 단계 함수에서 보이게 한다. 더 깊은 helper에 숨기지 않는다.
- Tx 이름과 시작/참여 역할은 [Tx 읽기 단위](#application의-tx-이름과-읽기-단위)를 따른다.
  단계 함수가 Tx 경계를 소유하면 Execute가 그 함수를 직접 호출한다.

다음은 배치 설명용 발췌이며 오류 처리와 타입을 생략했다. 이름과 단계 수를 모든 Use Case에 강제하지 않는다.

```go
req, err := parse(cmd)
// ...
revision, err := s.authorizeOwner(ctx, req.owner)
// ...
result, replayed, err := s.findReplay(ctx, req, revision)
if err != nil || replayed {
	return result, err
}

allocatedID, err := s.allocateID(ctx)
// ...
return s.create(ctx, req, revision, allocatedID)
```

### Domain·Port·Adapter

- Domain: Aggregate 필드는 비공개로 두고, 상태 전이는 현재 상태를 검사해 error를 반환한다.
  자세한 기준은 [불변식과 수정 경계](#domain-불변식과-수정-경계)를 따른다.
- Domain: 긴 검증은 identity·artifact·약관 버전처럼 검증 목적별로 나눈다. 평가 순서와 오류 우선순위는 유지한다.
- Port: 소비자별로 작게 유지한다. 같은 타입의 인자가 이어지면 `key, fingerprint string`처럼 이름을 적는다.
- Postgres adapter: SQL 실행·행 해석·Domain 변환을 구분한다.
- HTTP adapter: handler에는 요청 해석 → Use Case 호출 → 응답 작성을 남기고, 반복되는 기술 검사는 공용 함수로 둔다.
- 기능별 권한처럼 항목마다 같은 모양의 if/switch가 늘어나는 곳은 표로 표현한다.

### 공통화와 크기

의미까지 같을 때만 공통화한다. 같은 순수 검증 함수와 같은 절차의 삭제 단계는 합칠 수 있다.
Account·Book·Import 생성처럼 Guard와 오류 우선순위가 다른 흐름은 모양이 비슷해도 합치지 않는다.
합치기 전에 각 구현의 작은 차이가 의도된 것인지 확인하고 보존한다.

아래 수치는 **검토 신호**다. 상한이나 CI 검사가 아니며, 수치를 맞추려고 의미 없는 helper를 만들지 않는다.

| 항목 | 검토 신호 | 판단할 때 볼 것 |
|---|---|---|
| Execute 길이 | 40줄 초과 | 단계 이름만으로 흐름이 읽히는가 |
| 일반 함수 길이 | 60줄 초과 | 여러 책임이 섞였는가. SQL 상수와 단순 필드 나열은 제외한다 |
| 중첩 | 3단계 초과 | early return이나 단계 함수로 풀 수 있는가 |
| 인자 수 | 6개 이상 | 함께 다니는 값을 요청 struct로 묶을 수 있는가 |

## 테스트·검사 기준

Domain은 잘못된 New/Restore·zero value·실패한 전이의 상태/이벤트 불변·copy ownership·복원 event 미발생을
검사한다. application은 권한 실패 시 Store/외부 호출 없음·rollback/UNKNOWN에서 성공 Result 없음을,
adapter는 실제 Row/constraint/CAS·HTTP 계약/size/cancel·Worker lease를 검증한다. 클래스 모양을 복제하는
mock 테스트보다 이 경계 실패 시나리오를 우선한다. 현재 구축 여부는 engineering 증적과 구분한다.

새 코드 리뷰에서 각 항목은 강제/조건부/해당 없음으로 판단한다. private validate 존재를 정규식으로 찾는
것만으로 불변식을 검증하지 않는다. 실제 compiler/import 검사와 의미 있는 테스트를 사용한다.

## 언어 근거와 프로젝트 선택

New/getter 이름과 embedding 동작의 근거는 [Effective Go](https://go.dev/doc/effective_go#names),
[constructors](https://go.dev/doc/effective_go#constructors), [embedding](https://go.dev/doc/effective_go#embedding)이다.
New/Restore 분리·setter 제한·이벤트 commit 순서는 이 서비스가 선택한 DDD/정합성 규칙이다.
