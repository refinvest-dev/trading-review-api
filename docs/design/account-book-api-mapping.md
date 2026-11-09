# Account·Book HTTP adapter 매핑 검토안

상태: **구현 전 검토안**. [context API 설계 DRAFT](https://github.com/refinvest-dev/context/blob/cd5cb3f11b3bab433a2c813355fb740464cb5164/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md)는 필드/중계 계약 후보의 소유 문서다.
현재 public/Compute OpenAPI·ADR-074 두 GET draft는 변경하지 않았으며 이 문서는 구체 mapper의 책임을 검토한다.
검토 기준 Go `4cf4eac1e067f6e0a028392a5e899b5a53032a75`, Core `38a804392af4f83f748da204f0265c4f8fc60215`, context 초안 `cd5cb3f11b3bab433a2c813355fb740464cb5164`.

## 현재 산출물과 흐름

[Domain 카드](account-book-domain.md) → [8개 Use Case 카드](account-book-usecases/README.md) →
context API 필드/중계 초안 → 이 문서 → 저장/Guard·잠금/ID·인계 설계 순서로 진행한다.
새 HTTP route·C/Q 타입·Store·인증/Worker를 구현하지 않는다. schema의 새 채택은 context 리뷰에서 한다.

```text
Core 인증/CSRF → 내부 Request + 서비스 credential/사용자 위임
  → Go HTTP inbound: 인증·header·path/query/body 검증
  → Command/Query → Application → Result 또는 error
  → whitelist Response/ErrorResponse → Core public mapping
```

모듈별 HTTP adapter는 모듈 내부에서 조립하고 module.go가 필요한 공개 handle을 제공한다.
bootstrap은 nested internal HTTP 패키지를 직접 import하지 않는다. 교차 삭제 HTTP는 Workflow가 소유하며
동일한 Record/Analysis lifecycle capability를 소비한다. 모든 Use Case interface/전역 Command bus는 만들지 않는다.

## 계층별 변환 책임

| 경계 | 변환/검증 | 피할 결합 |
|---|---|---|
| Core proxy | public Cookie/CSRF, 원본 내부 header 제거·인증/위임 재구성, 같은 key 전달, public 오류 변환 | Go의 현재 owner/Guard 대신 판단·legacy Trading Review 쓰기 병행 |
| Go HTTP Request | JSON tag·required/null·header/path/query·body 제한·enum/형식, actor 검증 경로와 결합 | client ownerId를 Principal로 신뢰·http.Request를 Command에 보관 |
| inbound C/Q | owner scope·명시 업무 값·key·대상 ID, 실제 소비자 의미 | SDK/SQL/JSON tag·상태 code·raw JWT·거대한 공통 Deps |
| Application/Domain | current owner/parent/Guard·멱등·업무 전제·Tx·순수 불변식 | ResponseWriter/status/공개 오류 message |
| Result → Response | 필드별 whitelist, ID 문자열·UTC 시각·page/nullable/0/false | Aggregate/Snapshot/DB row marshal·Result alias |
| error → ErrorResponse | 발생 경로·errors.Is/As → 승인 code/status/안전 message·correlation | err.Error()/driver 오류 공개·오류를 정상 Result에 포함 |

ctx는 첫 인자이며 deadline/cancel/trace 수명이다. DB scope·서비스/업무 입력을 Context lookup으로 숨기지 않는다.
actor struct가 exported라는 사실은 검증 증거가 아니다. 실제 인증 경로만 C/Q의 owner를 공급해야 한다.
현재 ownerquery는 in-process contract이며 JSON DTO·인증 proof·production route가 아니다.

## DTO 예시와 실제 매핑

다음은 **shape 설명 예시**다. import·body decoder·validation·인증/Tx/handler 전체를 생략했다.
컴파일/HTTP 검증한 새 코드가 아니며 Use Case의 타입을 구현/확정한 예제가 아니다.

```go
type createAccountRequest struct {
    Venue       string `json:"venue"`
    DisplayName string `json:"displayName"`
}

type accountResponse struct {
    ID          string    `json:"id"`
    Venue       string    `json:"venue"`
    DisplayName string    `json:"displayName"`
    Status      string    `json:"status"`
    CreatedAt   time.Time `json:"createdAt"`
}

// ownerquery.Account는 현재 실제 조회 값이며 HTTP 모델이 아니다.
func accountResponseFrom(value ownerquery.Account) accountResponse {
    return accountResponse{
        ID: value.ID, Venue: value.Venue, DisplayName: value.DisplayName,
        Status: value.Status, CreatedAt: value.CreatedAt.UTC(),
    }
}
```

필수 필드에는 omitempty를 붙이지 않는다. ID/CreatedAt가 잘못된 zero value이면 mapper가 임의 값으로
보정하지 않고 상위 검증/저장 오류로 다룬다. API Request와 C/Q는 처음 필드가 같더라도 alias하지 않는다.
CreateAccount의 owner는 body가 아니라 검증된 actor, key는 header다. Book AccountID는 path에서 공급하고
response는 `accountId`가 아닌 승인 wire 이름 `tradingAccountId`로 변환한다.

| Use Case/Result | HTTP adapter에서 확인할 핵심 |
|---|---|
| Create/Get Account → AccountView | 현재 5개 public 필드만, 201/200은 adapter 책임. replay도 current Guard 확인 뒤 같은 identity |
| Create/Get Book → BookView | 현 schema에 없는 displayName 추가는 context 제안. latest pointers의 없음을 미조회와 구분, default null로 감추지 않음 |
| List Accounts/Books → Page | items []/page 0/size/total 0 보존. 같은 snapshot·정렬·total 의미는 Reader/Application 책임 |
| Delete Account/Book → DeletionView | 신규 접수·replay의 상태 구분, 202가 purge 완료 아님. requested scope/count/component/backup·failure를 실제 영속 상태에서 변환 |

nullable scalar는 *T로 두 상태를 표현할 수 있지만, pointer nil 하나로 "미조회·명시 없음·생략"을 모두
해결했다고 가정하지 않는다. 현재 optional nullable pointer는 승인된 omission 정책을 mapper에서 선택한다.
필드의 부재 의미가 미정이면 generic Option class를 먼저 만들지 말고 projection/계약을 확정한다.
새 metadata microsecond pin은 별도 제안이며 모든 time 값을 응답 직전에 일괄 truncate하지 않는다.

## Decode·error·proxy에서 필요한 규칙

- JSON 표면은 typed DTO로 받는다. 큰 ID를 map[string]any 기본 float64로 변환하지 않는다.
- required/null·unknown/중복 key·대소문자 field·후행 JSON을 확인한다. Go decoder 기본값이나 Core annotation만으로 준수 완료라 하지 않는다.
- page/size는 누락에만 default, 정수 overflow와 page*size를 검사한다. valid 0/false/빈 목록을 누락시키지 않는다.
- 입력 크기/단일 header·media type 한도와 timeout 수치는 승인 계약/측정으로 정한다. .env 설정 기본값만으로 제품 제한을 발명하지 않는다.
- 인증·현재 authority를 먼저 검증하고 owner-filtered 조회/Guard로 진입한다. 인증 실패에 resource lookup/claim·민감한 로그를 남기지 않는다.
- 같은 입력/키 재전송의 fingerprint/namespace는 변경하지 않는다. Core proxy가 timeout 뒤 새 key/기본값을 만들지 않는다.
- ErrorResponse는 승인 필드로 mapping한다. 기존 Core 부가 userAction/occurredAt을 Go에 자동 복제하지 않는다.
- 내부 401/403과 브라우저 미인증/CSRF를 구분한다. 내부 challenge/Set-Cookie/redirect/login HTML을 blind relay하지 않는다.
- 유효 traceparent/tracestate만 연결하며 baggage/credential/거래값은 전달하지 않는다. error traceId와 span의 correlation을 정의한다.
- commit UNKNOWN/cleanup 오류가 있으면 caller cancellation만으로 덮지 않는다. timeout을 "접수되지 않음"으로 해석하지 않는다.
- request ctx 취소는 이미 commit된 삭제/purge를 취소하지 않는다. Worker는 영속 request/checkpoint와 현재 Guard를 사용한다.
- context DRAFT의 새 write audience/scope·no-store·중계 오류/profile 제안은 production verifier/route에 적용하지 않는다.

## 기존 코드 차이와 채택 전 작업

| 차이 | 후속 작업 |
|---|---|
| Go generic ownerquery.Request, View에 wire tag 없음 | 실제 HTTP consumer와 의미별 Query mapping 설계. contract를 그대로 JSON으로 노출하지 않음 |
| Core BookResponse에 displayName/latest pointers 없음 | context DRAFT의 필드별 호환성 결정을 따라 mapper/조회 근거를 함께 변경 |
| Core DeletionResponse에 startedAt 없음, nullable serializer 의미 미검증 | optional/null·실제 영속 시작 시각 여부를 확인. created/requestedAt으로 대체 금지 |
| ErrorResponse schema와 Core 실제 부가 필드·UUID trace·message=code | 허용 필드/메시지 catalog·상관관계/중계 오류 결정. 새 code를 Go에서 선제 도입하지 않음 |
| public operation별 error 선언과 실제 410/입력/의존 실패 차이 | context OpenAPI 후속 채택 PR에서 먼저 정리 |
| archive list/get/delete 비대칭 | context 정책 결정 후 기존 Go 보류 의미와 mapper 동시 반영 |
| 두 GET draft 전용 read 인증 | 8개 통합 여부·새 profile/권한·Core issuer/authority·키 운영을 채택 전에 검증 |
| 삭제 202 뒤 status 조회 필요 | public getTradingDeletionRequest의 내부 control query/전 owner 권한 후속 설계 |

이 문서는 필드 매핑 검토안 작성까지다. context 초안의 승인/정본 wire 변경·Core snapshot 전파·HTTP/DB 검증은
별도다. [Account/Book 저장/Tx·인계 검토안](account-book-storage/README.md)에 실제 소비자·잠금/멱등/삭제 control,
metadata/ID 운영·DB 인계·수용 계획을 연결했다. 다음은 잔여 결정을 리뷰해 확정 범위를 정하는 단계다.
미확정 제품 정책은 그 설계와 연결해 context에서 결정한다.

## 후속 검증 계획

아직 실행하지 않은 계획: 8개 operation schema-positive/negative, omitted/null/unknown/중복 key,
int64 경계·Unicode/zone·timestamp round-trip, page []/0·deletion false/null·legacy partial count,
서비스/사용자 인증 분리·header 주입 제거·trace/no-store·민감 오류 제거, 응답 유실·동일 key replay·disconnect/
UNKNOWN·purge 뒤 control 조회. 기존 기술 CI 통과는 이 경로 전체의 실행 증거가 아니다.

관련 내부 기준: [24 오류](../architecture/24-error-contracts.md), [25 값/NULL](../architecture/25-time-values-null.md),
[28 입출력](../architecture/28-usecase-api-boundaries.md), [현재 구현](../../engineering/IMPLEMENTATION_STATUS.md).

## P01/P02 소비자 대조: 적용할 계층과 mapper 의미

[Context P01/P02 source·수용 리뷰](https://github.com/refinvest-dev/context/blob/d9f36bde8b0621e0f28dfab39386d8cc761f1880/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md#p01p02의-현재-코드소비자-대조와-수용-계획)는 제품 후보의
소유 문서다. P01-C01~C12와 P02-C01~C06은 실행하지 않은 계획이며 정본 Scenario ID가 아니다.
Account의 archive Get/List·생성 replay·삭제는 현재 Core에서도 이미 허용된다. Book의 단건/목록/생성 replay/
직접 삭제는 그와 다르며, Book Domain requestDeletion도 ACTIVE만 허용하므로 Service 조건만 바꿔서는 안 된다.
Account 하위 Book cascade는 이미 ARCHIVED를 포함한다. 실제 제품 정책 채택 전 source를 변경하지 않는다.

| Go 경계 | 필요한 검토·향후 명세 |
|---|---|
| Domain/access | Account/Book·parent의 archive와 삭제를 구분. ErrArchived→ErrUnavailable인 현 Book read 보류를 조용히 제거하지 않음 |
| Query Reader | owner·current Guard와 같은 판정 snapshot. 목록 items/total의 상태 predicate·정렬 일치. 일반 읽기에 write lock을 추가하지 않음 |
| Application/command | 신규 생성과 검증된 replay를 구분. archived parent 신규 생성 차단과 현재 scope 권한을 유지. 상태/error precedence는 P03/T01에 연결 |
| 삭제 Workflow/Domain | 직접 Book 삭제와 상위 cascade의 상태 전이·fence·generation·request/checklist·Tx를 함께 대조. old child request를 재접수로 덮지 않음 |
| Result/read projection | 이름은 저장 근거를 전달. latest pointer의 미조회·확인된 부재·유효 값 세 의미를 caller에게 전달. HTTP/pgx 타입을 Result에 넣지 않음 |
| HTTP adapter | approved wire의 필드·null/omission을 변환. projection의 DisplayName/AccountID를 무조건 marshal하지 않고 tradingAccountId 등 wire 이름을 명시 |

현재 Core Result/Go ownerquery에는 latest pointer가 없으며 Core row에 latestLedgerRevisionId가 있다는 사실만으로
HTTP mapper가 이를 조회했다고 판단하지 않는다. 기존 public Book에는 displayName이 없고 9-operation draft의
local allOf에만 optional로 제안돼 있다. Core 중계에서 그대로 public으로 출력하는 정책도 별도 채택 범위다.
고정 Web source에는 전용 Trading Review consumer가 검색되지 않았지만 배포·외부 consumer의 부재/호환성 증거는 아니다.

### 응답 encode에서만 세 상태를 표현하는 Go 예

아래는 HTTP DTO 후보의 **표준 라이브러리 직렬화 예**다. 실제 Query/Result/Domain/HTTP handler를 만든 것이
아니며 공통 nullable type이나 모든 DTO의 이중 pointer를 강제하지 않는다. 이 response encode 표현을
request decode에 그대로 사용해 omitted/null 구분이 해결됐다고 주장하지 않는다.

```go
type latestResponse struct {
    LatestRevisionID **string `json:"latestRevisionId,omitempty"`
}

unknown := latestResponse{} // 미조회: {}

var noRevision *string
knownNone := latestResponse{LatestRevisionID: &noRevision} // 확인된 부재: null

id := "11111111-1111-4111-8111-111111111111" // 이미 검증·변환한 opaque Revision ID
value := &id
knownValue := latestResponse{LatestRevisionID: &value} // 유효 값: ID 문자열
```

adapter가 만든 값/pointer이며 Domain 내부 mutable pointer를 노출하지 않는다. 실제 read projection에는
업무 의미의 조회 여부와 typed ID/부재를 표현하고, HTTP 경계에서 문자열·omission/null로 변환하는 방향이다.
미지원 저장 ID·잘못된 빈 ID·다른 owner/Book의 pointer·미공개 staging은 unknown/null로 감추지 않고 오류로 처리한다.
단일 `*string`+omitempty의 nil은 생략되므로 확인된 부재의 명시 null까지 표현했다고 볼 수 없다.

이 예제의 세 JSON 출력만 별도 실행해 확인했다. 실제 DB의 latest 정확성·권한·경합·API/legacy consumer
검증은 하지 않았다. Book page의 모든 item과 Create/Get/replay에 같은 의미를 적용할지는 채택/소비자 리뷰 대상이다.
공개 필드의 required 변경이나 새 endpoint·범용 Option 타입·직렬화 라이브러리는 추가하지 않는다.

## P03/P04 오류·인증·실행 수명 적용 지점

[Context 경계 리뷰](https://github.com/refinvest-dev/context/blob/977d16a13af86aca4974b5c57b84e1303730a75a/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md#p03p04-오류인증수명-경계-리뷰)는 내부→public 오류·안전한 한국어 catalog·
trace·operation별 응답·인증/timeout/취소 후보의 소유 문서다. 새 문구·502/504 공개 code·쓰기 profile을
이 Go 문서에서 채택하지 않는다. P03-E01~E08/P04-A01~A12는 미실행 수용 계획이다.

### 오류는 발생 경로와 commit 결과를 함께 분류

| 단계/소유자 | 향후 구현에서 지킬 명세 |
|---|---|
| Domain | 입력/상태 의미의 error 반환. HTTP status·안전한 한국어 문구·SQL/토큰 없음. New의 입력 오류와 Restore의 저장 손상은 상위 경계에서 구분 |
| persistence/Compute adapter | 알려진 port 의미로 변환. raw driver를 %w/errors.Join으로 공개 계약에 이어 붙이지 않음. write 0건/unique를 일괄 conflict로 축약하지 않음 |
| Application/Tx bridge | errors.Is/As로 분류하되 발생 단계와 known abort/UNKNOWN/cleanup 상태 보존. cancel/deadline과 UNKNOWN이 함께 있으면 단일 Is 일치로 rollback 확정하지 않음 |
| HTTP error mapper | 승인된 code/status/message·retryable/details·correlation만 구성. client disconnect로 전송 불가하면 강제 응답/새 499를 만들지 않음. 성공 header를 commit 전에 쓰지 않음 |
| Core proxy | Go service/위임 인증·caller 불허와 사용자 Member 거절을 구분. HTML/redirect/unknown envelope·internal challenge를 그대로 public에 전달하지 않음 |

Core의 broad IllegalArgumentException→400을 Go에서 모든 error→400으로 복제하지 않는다. 현재
ownerquery.ErrUnavailable의 축약도 신규 command의 완성된 오류 분류로 사용하지 않는다.
P03-R1의 Guard·matched replay·신규 state·claim 권장 순서를 T01의 실제 fence/Tx에 연결한다.
Runner의 cleanup Context/UNKNOWN 복구는 [ADR-0001](../adr/0001-transaction-bound-capabilities.md),
safe wrapping과 joined 원인은 [24번](../architecture/24-error-contracts.md)을 유지한다.
공통 BaseException/Result[T] 오류 envelope·전역 거대 error enum·문자열 비교 분기는 추가하지 않는다.

traceparent/tracestate는 검증된 요청 상관관계이며 actor/owner의 근거가 아니다. 오류 traceId는 승인된
형식/상한의 correlation 값으로 명시 매핑한다. Core UUID를 W3C trace-id로 가장하거나 raw token/SQL/
원문·subject/jti/hash를 error·로그·baggage에 복제하지 않는다. Web 공통 ApiError는 현재 traceId/retryable/
details를 보존하지 않으므로 새 Go diagnostic UX가 이미 구현됐다고 하지 않는다.

### 인증은 profile과 실제 호출 경로를 함께 검토

기존 experiments/memberauthority의 Audience/Scope와 ReadAllowed는 두 GET 전용이다. 기존 실험은
account-book:v1의 read/create/delete 검증자가 아니며 문자열 교체/범용 scope 허용만으로 production에
연결하지 않는다. issuer·trusted key/caller registry·authority의 claim binding·route 허용을 함께 리뷰한다.
Verified Principal은 inbound 검증 경로에서만 만들고 body ownerId나 public struct 생성만으로 신뢰를 증명하지 않는다.

실제 callback은 Core proxy→Go gate→Core authority다. Core proxy는 Tx/lock·authority 처리 자원을 잡은 채
Go를 기다리지 않고 authority는 Go를 재호출하지 않는다. Go의 외부 RPC도 DB Tx 밖에서 수행한다.
작은 소비자 인터페이스/함수 주입은 허용하지만 임의 callback의 즉시 종료·cooperative cancellation을 Go Context가
강제해 준다고 가정하지 않는다. 신뢰된 registry/clock getter도 유한·비차단/오류 안전성 계약이 필요하다.

Member authority snapshot은 Go owner/삭제 Guard·DB commit과 다른 시점이다. 기존 제한된 read의
철회 규칙을 write admission의 즉시 차단 증거로 사용하지 않는다. Member 차단 완료와 write commit 사이의
의미·조율은 P04의 미확정 gate이며, Go가 임의로 Core Member table을 잠그거나 RPC를 Tx 안에 넣어 해결하지 않는다.

### 요청·Tx cleanup·Worker 수명

Account/Book 생성은 동기 metadata command다. 요청이 끝났다는 이유로 장기 Run을 만들거나
context.Background()로 DB command를 방치하지 않는다. 확정 commit 뒤 응답이 유실되면 같은 owner/
operation/key/body로 복구하고, 새 위임 jti/hop trace를 멱등 identity로 사용하지 않는다.
DB callback의 capability를 goroutine/Worker로 넘기거나 종료된 Scope를 재사용하지 않는다.

durable 삭제 202 뒤에는 요청 Context와 분리된 Worker의 프로세스/lease·영속 checkpoint 수명을 사용한다.
request timeout·통신 timeout·attempt/전체 Run deadline·lease와 token expiry는 서로 다르다. 재시작이나
새 HTTP retry로 업무 deadline을 연장하지 않는다. rollback cleanup만 Runner 규약의 독립 유한 Context로 수행한다.
위임 토큰을 저장해 Worker가 authority를 반복 호출하는 설계를 만들지 않는다. 현재 9개 operation에 별도
작업 cancel endpoint는 없으며, abort/삭제 status 조회를 새 cancel command로 취급하지 않는다.

operation별 404/410 초안은 ListAccounts의 개별 resource 오류를 제거하고 CreateAccount replay의 missing
target을 표현하도록 수정했다. public/Compute·기존 두 GET/Member authority OpenAPI는 그대로다.
새 authority/키/권한·취소·commit 경합/HTTP 연결은 구현·검증하지 않았으며 [Context 사례](https://github.com/refinvest-dev/context/blob/977d16a13af86aca4974b5c57b84e1303730a75a/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md#p03p04-수용-계획과-다음-순서)와 T01~T05에 연결한다.
