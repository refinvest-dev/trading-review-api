# Trading Review 구현 전 설계 재검토

> **후속 채택(2026-11-16):** [ADR-082 확정 정책](../docs/design/workflow-request-profile.md)이 현재 기준이다.
> 아래 ADR-082의 미채택·권고·수치 보류/int32 후보는 검토 당시 기록이다. 원 관측/고정 source는 보존하며 현재 정책을 덮어쓰지 않는다.
> 신규 profile 원칙·상한·압축 미지원/400·413·415는 채택됐고, 정확 wire/consumer·실제 검증/활성화는 별도다.

현재 상태는 [설계 준비도](DESIGN_READINESS.md)·[업무별 지도](../docs/design/README.md)를 먼저 읽는다.
이 문서는 초기 재검토 기준과 단계별 source/작성 경과를 보존한다. 아래 ‘현재/다음’·미채택/미병합 표기는 작성 당시 범위이며 최신 정책 상태를 대체하지 않는다.
채택한 원칙은 Context 정본, 실제 코드는 [구현 현황](IMPLEMENTATION_STATUS.md), 실행 결과는 해당 SHA의 리뷰 증적을 따른다.

> **2026-11-15 정책 채택:** [ADR-080 연결](../docs/design/workflow-policy-decisions.md)·[기록](WORKFLOW_POLICY_ADOPTION_REVIEW.md)이 ①~④ 원칙의 현재 상태다.
> 아래 과거 미채택 기록은 당시 증적이며 새 채택을 취소하지 않는다. exact API/오류·receipt 수명/삭제·멱등성/profile/legacy는 관련 구현 전 문서 설계에서 확정한다.
> 구체 물리 model/SQL·Port/함수는 의미·Tx/오류 경계 안에서 상세 설계·구현 검증으로 구체화한다. 업무 구현/활성화·운영 인계는 별도다.


상태: **설계 검토 단계·새 업무 코드 구현 중단**. 기존 구현은 참고/검증 자료이며 앞으로의 기능 명세를
자동으로 확정하지 않는다. 이번 변경은 Markdown뿐이며 source/DDL/OpenAPI·실행 환경을 바꾸지 않는다.

검토일 2026-11-09. Go `ab5c8c7b566189c2c1b26296907241e216ffc0c4`, Core `38a804392af4f83f748da204f0265c4f8fc60215`, context `8aaebfd638bec8c6463250436fe41dd1acb42865` 기준이다.
Go 모델·allocator PR #20은 이미 merge됐지만 그것을 Store/신규 Use Case·API 구현 승인으로 확대하지 않는다.

## 설계 작업 순서

1. 전체 Domain 지도: tradingrecord/analysis/workflow 책임, Aggregate·Entity/VO·참조·불변식·상태.
2. Account/Book Domain 카드: 기존 정의와 코드 차이를 설명하고 우선 확정한다. 다음 업무군도 같은 방식으로 반복한다.
3. Use Case 카드: command/query 입력·result·actor/Guard·상태 전이·멱등성·오류·Tx/cancel·수용 조건.
4. API 필드/매핑 표: 현재 public req/res와 내부 Go API를 구분하고 필요한 변경은 context에서 먼저 리뷰한다.
5. 저장 계약·SQL 잠금/precision·ID 운영·migration·Acceptance/test 계획.
6. 위 명세를 리뷰해 확정한 범위를 명시한 뒤 구현 단계로 전환한다. "다음 작업"만으로 검토안을 코드로 바꾸지 않는다.

이미 정본에 있는 사항, Go 코드의 현재 사실, 수정 제안을 구분한다. 미확정 숫자/enum/endpoint를 예제에서 승인하지 않는다.
[Use Case/API 경계 검토안](../docs/architecture/28-usecase-api-boundaries.md)을 공통 형식으로 사용한다.

## 전체 업무 지도: 현재 정본 기준

| 영역 | 모델/책임 | Use Case 묶음과 추가 설계 |
|---|---|---|
| TradingRecord | Account·Book, ImportSession/Artifact·NormalizationRun, immutable LedgerRevision·근거·Guard/Generation/Tombstone | 계정/Book 생성·조회, import/upload/검증·재시도, revision 조회·발행. Session 소속 Run의 변경 권위·pin을 상세화 |
| Analysis | 특정 Revision/version/config에 고정한 AnalysisRun·결과/Metric/Finding/Evidence | 접수·상태/결과/근거 조회, 실행·검증·발행·ACK·purge. 내부 Aggregate/immutable 결과 경계 카드 필요 |
| Workflow | 교차 삭제·복합 재처리의 Application 조율 | request/process/publish/cancel. 별도 Aggregate·workflow engine 없이 모듈 소유 상태·checkpoint 사용 |
| Core/Gateway | 브라우저 인증/CSRF·서비스 인증/사용자 위임 전달·중계 | Go의 소유권/현재 Guard 검증을 대신하지 않음. 신규 내부 command wire는 미확정 |

Module과 Aggregate는 같은 경계가 아니다. Account와 Book은 별도 Aggregate이며 Book은 owner/account/venue를
일관되게 참조한다. 물리 table 분리로 Aggregate를 판단하지 않고 Repo/DTO를 Domain 모델로 쓰지 않는다.
기존 UUID·version/hash·Compute 계약은 Snowflake 결정만으로 바꾸지 않는다.

## Account/Book Domain 카드 초안

[상세 Domain 카드](../docs/design/account-book-domain.md)에 필드 권위·New/Restore/행동·parent 전달·lifecycle·
이름/zone/시각·오류·수정 후보와 후속 검증 계획을 정리했다. 아래는 최초 범위 요약이다.
부모 createdAt 비교는 Go에만 있는 추가 조건으로 제거 검토를 권장하며, 현 parent 인자는 우선 유지하는 안이다.
현재는 검토안 작성까지이며 제품 정책 확정/업무 구현 완료가 아니다.
[8개 Use Case 상세 카드](../docs/design/account-book-usecases/README.md)에 공통 기준과 Account/Book별
C/Q·Result·Guard·멱등/Tx·오류/취소·수용 조건을 작성했다.
[API 필드/adapter 매핑](../docs/design/account-book-api-mapping.md)과 연결된 context DRAFT에 public req/res·
새 내부 wire/권한·중계 오류 검토안을 작성했다.
[저장/Tx·인계 검토안](../docs/design/account-book-storage/README.md)에 실제 소비자 Port·Guard/잠금·
멱등/삭제 control·ID/metadata·인계와 수용 계획을 연결했다.
[잔여 결정 리뷰](../docs/design/account-book-decisions.md)에 P01~P04/T01~T05/E01~E02 우선안과 대안·
채택/증적 상태를 정리했다. [계약 초안 연결](../docs/design/account-book-contract-draft.md)에서 Context ADR-075와
9개 operation OpenAPI·정적 예제/거부 사례·mapping 후보를 구체화했다. 다음은 그 후보의 정책/consumer·
profile/오류·저장 정합성·ID/인계 gate를 리뷰하는 단계다. P01/P02는 [API mapping의 소비자/계층 대조](../docs/design/account-book-api-mapping.md#p01p02-소비자-대조-적용할-계층과-mapper-의미)와 Context의 18개 미실행 수용 계획으로 구체화했다. P03/P04도 [오류·인증·수명 적용 지점](../docs/design/account-book-api-mapping.md#p03p04-오류인증실행-수명-적용-지점)과 Context의 20개 미실행 수용 계획으로 구체화했다.
T01~T03은 [writer/Tx 상세](../docs/design/account-book-storage/transactions.md#t01-후속-source-대조와-writer-graph)와
[Root 이후 control·overlap/count](../docs/design/account-book-storage/control-and-overlap.md)에 구체화했다.
신규 18개 기술·10개 제품 수용 계획은 미실행이다.
T04/T05는 [ID·값 상세](../docs/design/account-book-storage/identity-and-values.md)와
[로컬 비교 기록](ACCOUNT_BOOK_MODEL_VERIFICATION.md#t04t05-값-표현의-로컬-비교-증거)에 연결했다.
기존 allocator 순수 테스트 3개와 이름 13개·시간 8개·JSON 8개 표준 라이브러리 비교를 실제 DB/HTTP 검증과 구분했다.
추가 제품 8개·기술 12개 계획은 미실행이다. E01/E02는 [로컬 관측](ENVIRONMENT_HANDOVER_REVIEW.md)과
[환경/중단 인계](../docs/design/account-book-storage/environment-handover.md)에 연결했다.
로컬 Core 후보·integration을 read-only 조사했고 실제 배포 대상·authority·운영 중단/복구와 새 기술 계획 10개는 미검증이다.
다음은 대상 확인과 수용 정책 채택/잔여 계약 리뷰다.
실제 업무 구현은 시작하지 않는다.
Core의 반올림 source를 확인해 이전 metadata truncate 제안을 수정 후보로 갱신했다. 실제 코드/SQL 변경은 없다.
archive 목록/단건 차이·operation별 410 누락·삭제 replay/control 경로·ID 발급/lock 순서는 남은 검토 항목이다.

| 모델 | 의미·불변식 | 현재 구현과 검토 지점 |
|---|---|---|
| Account | 사용자가 선언한 venue account container. owner/venue 고정, 이름·lifecycle·generation·metadata/version 소유 | Go New/Restore/Rename/Snapshot 구현. Rename/Archive public 기능의 존재를 뜻하지 않음 |
| Book | 독립 복원 경계. account/owner/venue와 product/mode/settlement 조합 일치 | Go New가 complete Account를 받음. 순수 parent 값으로 좁힐지 검토하되 fresh DB Guard를 대체하지 않음 |
| ID/참조 | 신규 Root는 Snowflake, 기존 opaque UUID/관계는 보존 | bigint Account/Book과 UUID Revision 참조의 표현·migration을 구분 |
| 이름/시각/zone | 원문·허용 길이·IANA 의미, 저장 시각/precision·생성/수정 순서 | Unicode와 Kotlin UTF-16 차이, metadata microsecond 왕복, 고정 IANA catalog 호환성을 확정 |
| lifecycle | owner/삭제 우선권·generation·허용 상태 전이 | ARCHIVED 조회/새 child 생성/삭제 정책을 각각 명시; 새 archive endpoint를 추정하지 않음 |

Getter/setter·New/Restore·이벤트는 형식보다 실제 불변식/소비를 기준으로 한다. 공통 BaseAggregate나
사용되지 않는 event buffer는 추가하지 않는다. Domain 오류의 새 입력/저장 손상 경로를 구분한다.

## Account/Book Use Case 목록: 현재 계약과 제안 형식

아래 업무 자체는 context의 기존 surface다. C/Q/Result 이름과 필드는 Go 상세 검토안이며 코드 선언이 아니다.
모든 입력의 owner는 검증된 actor에서 공급한다. 표의 필드는 actor 외 업무 필드다.

| Use Case | 입력 후보 | Result 의미 | 현재 public API |
|---|---|---|---|
| CreateAccount | venue, displayName, idempotency key | 생성/동일 요청의 현재 Account 값 | POST /trading-accounts, 201 |
| GetAccount | accountId | 허용된 Account 조회 값 | GET /trading-accounts/{id}, 200 |
| ListAccounts | page, size | bounded Account 목록 + page/size/total | GET /trading-accounts, 200 page |
| CreateBook | path accountId, displayName, productFamily, positionMode, settlementAsset, reviewTimezone, key | 생성/동일 요청의 Book 값 | POST /trading-accounts/{id}/books, 201 |
| GetBook | bookId | 현재 parent/Guard를 통과한 Book 조회 값 | GET /trading-books/{id}, 200 |
| ListBooks | accountId, page, size | 부모 검증 후 bounded Book 목록/page | GET /trading-accounts/{id}/books, 200 page |
| DeleteAccount | accountId, key | 삭제 접수·DeletionRequest 값, purge 완료 아님 | DELETE /trading-accounts/{id}, 202 |
| DeleteBook | bookId, key | 삭제 접수·DeletionRequest 값, purge 완료 아님 | DELETE /trading-books/{id}, 202 |

삭제는 전체 설계에서 Workflow가 조율하고 각 모듈이 소유 단계를 수행한다. 단순 Store.Delete/CRUD로 대체하지 않는다.
Rename·Archive·일반 Update API는 현 surface에 없으므로 Use Case/endpoint를 자동 추가하지 않는다.
client expectedVersion·새 cursor·새 오류 code는 별도 context 검토가 필요하다. Store.Update도 실제 소비자 없이 선제 생성하지 않는다.

### CreateBook 카드에서 먼저 확정할 상세

- 목적/전제: 검증된 owner의 현재 ACTIVE Account 아래 허용 조합의 Book 생성.
- 입력 출처: actor는 검증 경로, accountId는 path, key는 header, 업무 속성은 body. ID/createdAt/version은 client 입력이 아님.
- 입력/Domain: 필수 값·길이·enum·IANA와 parent chain. framework annotation에만 불변식을 맡기지 않음.
- 성공/replay: 현재 201과 동일 resource 의미를 보존. operation namespace와 fingerprint는 Kotlin/정본을 대조.
- 저장: 현재 parent·tombstone·generation을 lock 아래 확인하고 Book와 idempotency mapping을 같은 Tx에 저장.
- 오류: foreign/absent 숨김, owned 삭제·archive·입력·key 충돌·dependency/UNKNOWN을 구분. 공개 code/message는 정본.
- ID/시간: 새 ID 발급과 pin 시점·불필요한 replay 발급·metadata precision을 결정. per-ID DB Tx를 그대로 전제하지 않음.
- 경합/취소: 같은 key 중복·다른 payload·삭제 선행/생성 선행·commit 실패/UNKNOWN·commit 뒤 caller 취소의 수용 기준.

Account 생성은 현재 parent Account가 없는 별도 경우다. Member FK 존재 여부를 Go의 Member 권위 인증으로
해석하지 않으며 회원 차단/탈퇴의 생성 차단 책임을 auth/수명주기 설계와 연결한다.

## API DTO 대조와 수정 제안

| 항목 | 관측한 사실 | 제안/확정 위치 |
|---|---|---|
| Account req/res | Core가 Request→Command/Query→Result→Response로 이미 분리 | 유지. Go에도 같은 책임 분리 적용 |
| Book displayName | request·Domain·Core TradingBookResult·Go 조회 값에는 있음. context TradingBook schema와 Core TradingBookResponse에는 없음 | 응답에 필요하면 context 필드/호환성부터 제안. 현재 누락을 Go에서 임의 보정하지 않음 |
| latest pointers | context Book response에 optional nullable latestRevisionId/latestAnalysisRunId가 있음. 현 Go ownerquery에는 없음 | 현재 read projection을 완성된 공개 response로 취급하지 않음. pin/없음·null·소유 모듈·조회 정책 설계 |
| 내부 API | public Core OpenAPI와 ADR-074 두 GET draft가 존재 | 신규 Core→Go create/list/delete req/res·headers/auth/error는 context에서 먼저 확정 |
| ID | 기존 API의 decimal string/opaque UUID와 내부 typed ID | JS 정밀도·legacy 참조 보존. Result와 response 사이 명시 변환 |
| 목록 | page/size/total, 기본 size 20/최대 100 | 같은 계약 유지. nil items→JSON null·새 cursor를 편의상 도입하지 않음 |
| version | Domain/DB의 optimistic version과 client stale-edit version은 별개 | API 필드 추가를 자동으로 하지 않음 |

### 경계별 타입 소유권

API req/res는 inbound HTTP adapter, Use Case C/Q/Result는 inbound port 또는 동일 의미의 실제 공개 contract가
소유한다. Domain/DB row/HTTP DTO를 서로 alias하지 않는다. Core Result.fromDomain 패턴은 내부 port에서
참고할 수 있지만 Go 모듈 공개 contract가 nested Domain을 import하게 만들지 않는다. 변환은 그 경계의
Application/adapter가 담당한다. HTTP status/header/ErrorResponse는 Use Case Result에 넣지 않는다.

## 기존 Go 코드의 재검토 목록

| 항목 | 현재 사실 | 수정 방향/검토 질문 |
|---|---|---|
| ownerquery.Request | OwnerID/ResourceID를 두 GET에서 공유 | GetAccountQuery/GetBookQuery처럼 의미가 드러나는 입력·Result로 명명할지. 당장 타입을 일괄 복제하지 않음 |
| ownerquery facade | bootstrap 실제 소비자가 있는 public contract | internal inbound와 같은 DTO면 직접 사용 가능. 모든 Use Case를 외부 contract로 공개하지 않음 |
| Scope와 Aggregate | 조회 projection·읽기 정책과 새 write 모델이 각각 존재 | Store/Guard/조회 projection의 소비·복원·현재성 경계를 상세화 |
| Book.New(parent Account) | parent Aggregate와 status를 이용해 chain 구성 | 작은 parent VO로 좁힐 필요·권한 snapshot 오용·모듈 내부 의존을 검토 |
| Domain 오류 | Account의 status/ErrInvalidState 등을 Book이 참조 | ownership·입력/저장 이상·API mapping을 정리. 공통 오류 부모/거대 enum을 추가하지 않음 |
| 이름/IANA/시각 | 기존 모델에서 특정 검증 방식을 구현 | 공개 입력·legacy·PostgreSQL precision까지 검토 후 해당 정책을 확정 |
| Snowflake | 사용 자체는 사용자 결정. ADR-0002는 per-ID durable DB 구현 | DB 왕복·장애 의존·node/restart·seed·대안 비교를 별도 재검토. 사용 결정과 발급 방식 승인을 구분 |
| 생성/업무 변경 | Store·멱등 creation·HTTP는 아직 미구현 | 설계 확정 전 코드를 이어 작성하지 않음. 기존 merge가 후속 구현 승인이 아님 |

## 설계 확정에 필요한 수용 조건

- caller/actor 검증·소유권·current Guard·archive/deletion 의미와 hidden 404·삭제 410 등 정본 taxonomy 대조.
- owner+operationId+key namespace, Kotlin UTF-8 byte length-prefix SHA-256 fingerprint·payload 범위/retention/replay.
- Record/Analysis/Workflow의 Tx 소유권, lock 순서·모든 writer 참여·scope inventory/checklist·UNKNOWN 복구.
- New/Restore/Store의 불변식·version 0/CAS·no-op, metadata precision 및 nullable/omitted 결과.
- request timeout과 durable job deadline·브라우저 취소와 취소 Use Case·trace/오류 민감정보 제한.
- DB/table/object/key/ID 소유권·baseline/seed·Core 기존 업무 중단·호환성/복구·Acceptance ID/검증 계획.

현재 정본의 기준을 먼저 보존하고, 바꿔야 할 제품 규칙/DTO는 context에서 제안→검토→확정한다.
이 문서의 표·예제만으로 DTO/Use Case/계약 변경을 채택하거나 runtime을 활성화하지 않는다.

## 읽은 근거

- [context Domain](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/DOMAIN.md),
  [Use Case/API](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_API.md),
  [OpenAPI](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/openapi/core-api.yaml)
- [Core inbound](https://github.com/refinvest-dev/core-api/tree/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound),
  [Core web](https://github.com/refinvest-dev/core-api/tree/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web)
- [Go ownerquery](../internal/modules/tradingrecord/contract/ownerquery/query.go),
  [모델 검증/구현](ACCOUNT_BOOK_MODEL_VERIFICATION.md),
  [현재 구현](IMPLEMENTATION_STATUS.md), [기존 설계 진입점](../ARCHITECTURE.md)

## Account/Book 검토 결과의 적용 경계

Account/Book 설계 산출물은 작성됐지만 다음 세 판단은 각각 확인한다.

| 판단 | 필요한 확인 | 단독으로 충분하지 않은 것 |
|---|---|---|
| 제품/계약 채택 | Context P01~P04·ADR-074/075, 이름/metadata/zone 후보의 채택 범위와 기존 consumer 의미 | 문서 merge·정적 예제 CI |
| 업무 구현 전환 | 명시한 첫 업무 범위·Domain/Use Case/API·오류/Guard/Tx·수용 기준과 구현 전환 | 일반 다음 요청·DB 대상 지정 |
| DB/운영 적용 | 실제 target/schema·authority/history·ID/권한·Core writer 중단·backup/복구/작업 인계 | 로컬 metadata 관측·Core 후보 smoke·Go 기술 readiness |

[현재 인계 기록](ENVIRONMENT_HANDOVER_REVIEW.md)의 고정 후보/main 검증과 원래 DB 관측의 시점을 구분한다.
snapshot/collector는 기존 Core/Compute/Web harness 증거이며 Go 업무 E2E가 아니다.
실제 DB target 미확정은 운영 적용의 gate다. 독립 설계 작업까지 전체 중단할 이유로 확대하지 않는다.

대상 경로는 [E01/E02 표](../docs/design/account-book-storage/environment-handover.md#e01-먼저-대상과-이력을-구분)를 따른다.
현재 Core 설정 후보는 TR 미설치인 공유 DB 후보이며 전체 DB가 비었다는 뜻이 아니다. legacy 대상이 따로 있으면
그 환경의 실제 inventory를 확보한다. integration은 격리 리허설용이며 인계 데이터의 대체가 아니다.

[Import Domain 카드](../docs/design/importing-domain/README.md)에 ImportSession·Artifact·NormalizationRun의
소유권·전이·pin/수명과 source 수정 후보를 작성했다. Session 소속 Run의 독립 상태,
upload/원본 근거·정규화 input pin·durable dispatch/ACK·Raw-only 수명을 정본과 source에 대조한다.
Account/Book의 미채택 계약을 승인된 전제로 가져오거나 새 Store/Worker/HTTP 구현을 시작하지 않는다.


## Import Domain 카드 이후

[Session/Artifact](../docs/design/importing-domain/session-and-artifacts.md)·
[Run/identity](../docs/design/importing-domain/normalization-run.md)·
[source 차이/수용 계획](../docs/design/importing-domain/review-and-acceptance.md)을 연결했다.
10개 source 리뷰 항목과 새 20개 미실행 계획을 정리했으며 Go importing 모델·Store/Use Case·HTTP/Worker는 추가하지 않았다.
[Import 9개 Use Case](../docs/design/importing-usecases/README.md)에 Create/Upload/Validate/Retry·조회/quality·
raw-only/Session 삭제의 C/Q/Result·API 매핑·Guard·오류/취소·멱등/Tx/외부 I/O 경계를 작성했다.
12개 source/정본 차이 리뷰와 새 24개 미실행 계획은 [별도 표](../docs/design/importing-usecases/review-and-acceptance.md)를 따른다.
[Context 계약 후보 연결](../docs/design/importing-contract-review.md)에 filename·VersionSet 선택·fingerprint/replay·
응답/coverage·오류의 ADR-076/IC-P01~P06 권장안과 실제 consumer·새 제품 계획 24개를 연결했다.
[내부 HTTP 초안](../docs/design/importing-http-contract-draft.md)에 9개 operation·별도 profile·DTO/오류와 정적 사례를 연결했다.
authority의 read-only wire 확장·쓰기 선형화·선행 snapshot/분류와 정책 채택은 미해결이며
[저장/Tx 검토](../docs/design/importing-storage/README.md)에 소비자 Reader/Store·일반 Update/Admission/Publication·
writer/lock graph·시각/UNKNOWN·Object/Stage/ACK·ID/legacy 인계를 다섯 문서로 작성했다.
10개 source 리뷰와 새 IST-A01~24는 미실행이다. [Worker 실행 명세](../docs/design/normalization-worker/README.md)에
W01~W10·source 대조 10건·NWR-A01~28 미실행 계획을 작성했다. create UNKNOWN·grant update의 durable identity와
독립 counter/clock·result transport/stage·ACK·runtime 부재/종료를 상세화했다.
[전파 기록](IMPORT_CONTRACT_PROPAGATION_REVIEW.md)의 최신 절에는 snapshot merge 후 실제 main sync/smoke도 확인했다.
[저장 Port/SQL 계약](../docs/design/importing-persistence/README.md)에 P01~P14의 실제 소비자 메서드·반환/오류·
Tx 단위·CAS/counter/clock과 source index/제약·request fence/전체 lock graph를 작성했다.
sealed exact stage checkpoint·scope-bound 삭제 proof·원 create/update intent의 물리 저장/인계는 후속 검증이다.
8개 source 리뷰·새 IPC-A01~16은 미실행이며 SQL/EXPLAIN을 실행하지 않았다.
[Import 통합 판정표](../docs/design/importing-decisions.md)와 [리뷰 기록](IMPORT_INTEGRATED_DESIGN_REVIEW.md)에
IT-T01~T08·제품/환경 잔여 조건·7개 리뷰 항목을 작성했다. request fence→carrier→parent와 Guard 뒤 semantic claim을
Account/Book·Import에 정합화하고 raw driver wrapping 경계를 명확히 했다. 기존 계획을 연결하며 새 테스트 목록을 복제하지 않았다.
[Ledger Domain/모듈 계약 카드](../docs/design/ledger-domain/README.md)에 bounded immutable Revision·Manifest·membership/근거·
ReviewUnit/Allocation/V2 supplement와 Record 공개 Facade·Analysis/Workflow·public Query 응답 경계를 작성했다.
10개 source 리뷰·새 LGR-A01~16은 미실행이다. 신규 Snowflake/legacy UUID의 물리 저장·createdAt/lineage·응답 완전성/증거 page는
후속 정책/consumer/물리 검토이며 기존 값 추정으로 해결하지 않는다.
[Ledger LUC-01~08 카드](../docs/design/ledger-usecases/README.md)에 public Query 2개·모듈 Query 4개·내부 발행 2개의
C/Q/Result·API 매핑·read/Tx·오류/수명과 LP01~05 후보를 작성했다. source 리뷰 10건·새 LUC-A01~20은 미실행이다.
[Context 계약 연결](../docs/design/ledger-contract-review.md)에 ADR-077 DRAFT·같은 LP01~05의 의미/대안·source consumer/호환성·
LR-G01~08·새 14개 미실행 계획과 전파/복구 순서를 작성했다. 후보는 여전히 미채택이며 현재 API/DDL을 바꾸지 않는다.
[Analysis Domain 카드](../docs/design/analysis-domain/README.md)에 Run/Config·source/input pin·불변 Result/Metric/Finding·
selection identity/근거·Record/Workflow·Lifecycle와 Go 생성/복원/오류를 작성했다.
source 차이 12건을 기록했고 새 AND-A01~18은 미실행이다. public Run 취소 projection·logical/source key·Metric/근거 매핑과
Core snapshot #129·실제 인계는 별도 gate다.
[Analysis AUC-01~10](../docs/design/analysis-usecases/README.md)에 public 8개·내부 발행 2개의 C/Q/Result·req/res·
read/Tx/Guard·durable 접수 뒤 once-only input binding을 작성했다. source 차이 12건·새 22개 수용 계획은 기록/미실행으로 구분한다.
[Analysis Context 연결](../docs/design/analysis-contract-review.md)에 ADR-078 DRAFT·같은 AP01~06의 의미/대안·consumer/legacy·
AR-G01~08·새 16개 미실행 계획과 전파/복구 순서를 작성했다. 후보는 미채택이며 current API/DDL을 바꾸지 않는다.
[Analysis HTTP 초안](../docs/design/analysis-http-contract-draft.md)에 public read 9개·내부 10개·service AND 서명 위임·
req/res·typed Metric/nullable classification/selection·오류/수명과 검증 한계를 연결했다.
[Analysis 저장/Tx](../docs/design/analysis-storage/README.md)에 접수/입력 채택·Run Store/전용 publication·
동일 실제 Tx/공통 잠금·UNKNOWN·현재 Guard/read snapshot·lifecycle와 source 10건/새 미실행 24개 계획을 구체화했다.
[Analysis Worker 명세](../docs/design/analysis-worker/README.md)에 AW01~11·202/200/create UNKNOWN·
두 grant mode/최초 receipt·counter/clock·bounded 수신/발행/ACK·Analytics remote absence gate·drain/join을 작성했다.
source 리뷰 10건·새 AWR-A01~28은 미실행이다.
[Analysis Port/SQL](../docs/design/analysis-persistence/README.md)에 APC-P01~15·receipt/오류·조건부 저장·
실제 source 제약/잠금·공유 자원/현재 권위와 source 8건·새 APC-A01~16 미실행 계획을 구체화했다.
[Analysis 통합 판정](../docs/design/analysis-decisions.md)·[리뷰 기록](ANALYSIS_INTEGRATED_DESIGN_REVIEW.md)에
AT-T01~09·계층별 불일치/생략 수정·기존 수용 계획/제품/증적 gate를 연결했다.
[Workflow Domain/Use Case 상세 설계](../docs/design/workflow/README.md)에 Record 두 Aggregate·Analysis checkpoint,
삭제 count/closure·actual absence/control·private R2/A2와 WUC-01~12의 C/Q/Result·Tx owner를 작성했다.
[리뷰](WORKFLOW_DOMAIN_USECASE_REVIEW.md)는 WFR-R01~12·기존 계획과 WF-G01~08의 미채택/증적 대기를 구분한다.
다음은 Context 후보 연결·Workflow 저장/Tx·실행 단계/Port 상세 검토다. SQL은 candidate shape이며 DB에서 실행하지 않았다.
이 문서 검토로 업무 구현 단계에 자동 전환하지 않는다.
authority/정책/운영 인계·업무 구현 전환은 별도다.
Account/Book 미채택 계약이나 새 retry 정책을 승인하지 않는다.

[Workflow Context 후보 연결](../docs/design/workflow-contract-review.md)과
[리뷰 기록](WORKFLOW_CONTRACT_REVIEW.md)에 ADR-079/WP01~04·WUC 영향·WR-G01~08을 연결했다.
명시 outputs·동기 410/422+durable 실패·원 receipt replay/명시 retry·accepted Session 보존/child는 미채택이다.
WF-G01/02는 후보 작성까지 진행했고 나머지 정책/물리/수명/실제 부재·authority/운영 gate도 열려 있다.
[삭제 저장/Tx·checkpoint](../docs/design/workflow-deletion-storage/README.md)와
[리뷰 기록](WORKFLOW_DELETION_STORAGE_REVIEW.md)에 WUC-01~04·원자 접수/count/closure·실행 proof·control/remediation을 상세화했다.
source 12건·기존 계획 연결이며 실제 SQL/semantic 수용은 미실행이다.
[재처리 저장/Tx·실행 단계](../docs/design/workflow-reprocessing-storage/README.md)와
[리뷰 기록](WORKFLOW_REPROCESSING_STORAGE_REVIEW.md)에 WUC-05/08~12·원 실패 receipt·child/BindOnce·stable private source·
parent/child lease·최종 공개/실패/UNKNOWN/ACK 수명을 상세화했다. source 12건/기존 계획 연결이며 SQL/semantic 수용은 미실행이다.
[Workflow Port/SQL](../docs/design/workflow-persistence/README.md)에 WFP-P01~19·receipt/오류·조건부 SQL/제약/전체 writer와
source 10건을 작성했다. [통합 판정](../docs/design/workflow-decisions.md)·[리뷰 기록](WORKFLOW_PERSISTENCE_INTEGRATED_REVIEW.md)에
WT-T01~08/WIR-R01~08·기존 계획/제품/증적 gate를 연결했다. SQL/semantic 수용은 미실행이다.
[Workflow HTTP/DTO 후보 연결](../docs/design/workflow-http-dto-review.md)·[리뷰 기록](WORKFLOW_HTTP_DTO_REVIEW.md)에
Context registry/field/receipt/authority 후보와 Go C/Q/Result·mapper 경계를 고정 연결했다.
후속 [Workflow OpenAPI 후보](../docs/design/workflow-openapi-review.md)·[기록](WORKFLOW_OPENAPI_REVIEW.md)은 Context 4+4 operation·정적 schema/예제/변이를
고정 연결한다. Go는 문서만 변경하며 새 업무 DTO/Use Case/HTTP/Worker·SQL을 구현하지 않는다.
후속 [consumer 통합 판정](../docs/design/workflow-consumer-review.md)·[기록](WORKFLOW_CONSUMER_REVIEW.md)은 선언/실제 source·legacy/원 receipt·
불명 pin·Web 중계/abort·child projection과 WR/WF 잔여 gate를 연결한다. 새 업무 코드/schema/hash/vector/SQL은 추가하지 않는다.
후속 [① identity/hash 논의](../docs/design/workflow-identity-policy-review.md)·[기록](WORKFLOW_IDENTITY_POLICY_REVIEW.md)은
검증 owner·신규 표현 후보와 legacy key/profile·중복 방지 조건을 연결한다. ① 미채택이며 ② binding·③ receipt·④ source pin은 뒤 논의다.
새 hash/vector/schema·업무 코드를 추가하지 않았다. 정적/문서 성공과 제품 채택/구현 전환은 별도다.


후속 [② binding 검토](../docs/design/workflow-binding-policy-review.md)·[기록](WORKFLOW_BINDING_POLICY_REVIEW.md)은
same-key request binding과 cross-key execution 동등성·reason/audit·retry parent 자격을 나누고 ① Config/legacy 권고 범위를 명확히 했다.
①/②는 미채택이며 새 hash/vector/schema·Store/Use Case/SQL/Worker/HTTP를 구현하지 않았다.
후속은 정확 채택 범위 확인과 ③ 원 admission receipt, 이후 ④ source pin 논의다. 문서/CI 성공을 의미 수용이나 정책 채택으로 보지 않는다.


후속 [③ receipt 검토](../docs/design/workflow-receipt-policy-review.md)·[기록](WORKFLOW_RECEIPT_POLICY_REVIEW.md)은
원 admission decision·현재 Run View/trace와 request별 수렴 audit·commit/응답 유실/UNKNOWN·TTL/삭제/legacy를 연결한다.
①~③은 미채택이며 새 receipt schema/hash/vector·Store/Use Case/SQL/HTTP/Worker 구현은 추가하지 않았다.
후속은 정확 채택 범위 확인과 ④ 불명 source pin 거절/기록 논의다. 기존 기술 CI와 새 업무 의미 수용을 구분한다.


후속 [④ source pin 검토](../docs/design/workflow-source-pin-policy-review.md)·[기록](WORKFLOW_SOURCE_PIN_POLICY_REVIEW.md)은
정상 legacy 부족·기술 오류·원 receipt UNKNOWN을 분리하고 지원 source 제한·versioned No-Run 거절을 미채택 후보로 연결한다.
현재422/Run·hash/schema를 바꾸거나 새 Store/SQL/HTTP/Worker·거절 응답·보관 예외를 구현하지 않았다.
①~④의 통합 채택/보류/수정 결정표와 variant/consumer·수명/삭제·실제 수용/전파 계획이 후속이다. 업무 구현은 별도다.


최신 [①~④ 통합 결정표](../docs/design/workflow-policy-decisions.md)·[기록](WORKFLOW_POLICY_DECISIONS_REVIEW.md)은
설계 채택 권고·조건부 보완·보류와 request intent/facts·No-Run variant/수명·FAILED 수렴의 연관 결정을 정리했다.
①~④는 미채택이며 schema/hash/vector·SQL·Store/Use Case/HTTP/Worker·migration을 새로 구현하지 않았다.
후속은 실제 결정 범위 기록과 필요한 계약/consumer·legacy·snapshot/sync·운영 수용 계획이며 업무 구현 전환은 별도다.


후속 [admission 상세 계약](../docs/design/workflow-admission-contract.md)·[기록](WORKFLOW_ADMISSION_CONTRACT_REVIEW.md)은
원 request/receipt·No-Run422 code/schema·분류/현재 Guard/Tx·consumer 조건을 구체화했다. Context DRAFT와 정적 검사는 업무 runtime 구현이 아니다.
수명 수치/보존 방식은 명시 선택 대기이며 새 Go Store/SQL/HTTP/Worker·TTL/cleanup은 구현하지 않았다. 채택된 ADR-080 원칙은 유지한다.


**2026-11-15 ADR-081 수명 확정**: [현재 정책 연결](../docs/design/workflow-admission-contract.md)·[기록](WORKFLOW_RECEIPT_RETENTION_REVIEW.md)이 과거 선택 대기보다 우선한다.
최소 원장 Book 수명·진단30일·삭제 후 최소 차단180일이며 명시 삭제·예약 공백 없는 전환·owner+operation key 차단을 따른다.
정책은 재승인하지 않는다. 새 SQL/TTL/cleanup·Store/HTTP/Worker를 구현한 것은 아니며 실제 저장/경합/삭제/복원 수용·운영 활성화는 별도다.

## ADR-081 후속 receipt 저장·Tx 설계

[receipt 저장 상세](../docs/design/workflow-receipt-storage/README.md)·[검토 기록](WORKFLOW_RECEIPT_STORAGE_REVIEW.md)에서
Record 소유 최소 원장/진단/차단·작은 Reader/Store 능력·key-first 예약 전환/해제·slot incarnation/claim/anchor CAS·bounded cleanup/restore를 읽는다.
채택된 Book 수명/P30D/control+P180D는 유지한다. 기존 namespace graph에 receipt mutation 참여를 보완했으며 parent 잠금 뒤 key를 추가하지 않는다.
기술 우선안/미실행 수용 계획이다. Context 정책/schema·업무 코드·SQL/DDL·cleanup·실제 경합/부재/복원·업무 구현 활성화를 추가한 것은 아니다.

## Receipt 필드·근거·key 보호 후속

[descriptor/decision](../docs/design/workflow-receipt-storage/descriptor-and-decision.md)·[witness/진단](../docs/design/workflow-receipt-storage/witness-and-diagnostics.md)에서
full request/Target/Config 경로·presence·원 decision·필수 근거 동수명과30일 진단 allowlist를 확인한다.
[key/control](../docs/design/workflow-receipt-storage/key-and-control-protection.md)·[codec/legacy](../docs/design/workflow-receipt-storage/legacy-and-codec.md)·[기록](WORKFLOW_RECEIPT_FIELDS_REVIEW.md)은
최소 key 보호 표현/쓰기 차단 정비 회전·root 독립 control·nested extension/값 동등성·정확 상한/이관 gate를 구체화한다.
ADR-080/081의 namespace/보존 기간은 유지한다. 기술 권고/미실행 계획이며 Context/schema·crypto/SQL·업무 구현/활성화는 추가하지 않았다.

## Receipt 물리 관계·SQL 우선안

[계약 경계](../docs/design/workflow-receipt-storage/contract-boundaries.md)·[물리 모델](../docs/design/workflow-receipt-storage/physical-model.md)·[SQL/잠금](../docs/design/workflow-receipt-storage/sql-and-lock-plan.md)에서
Context ADR-082 미채택 후보와 여섯 relation·FK/unique/index·profile SHARE→namespace advisory fence→slot/Guard/control·CAS/해제를 읽는다.
[수용 계획](../docs/design/workflow-receipt-storage/physical-review-and-acceptance.md)·[기록](WORKFLOW_RECEIPT_PHYSICAL_REVIEW.md)은 실제 FK/권한/이력·전체 writer/복원 gate를 구분한다.
현재 API/hash·ADR-080/081은 유지한다. 후보 수치/closed nested/시각 비교 채택·SQL 실행/DDL·업무 코드/운영 활성화는 수행하지 않았다.

## ADR-082 source 리뷰·기술 검증 범위

[채택 범위 리뷰](../docs/design/workflow-request-profile-review.md)·[기록](WORKFLOW_REQUEST_PROFILE_REVIEW.md)을 먼저 읽는다.
Config hash/DTO의 실제 표기 변화 때문에 기존 동일 instant 자동 동등화 권고를 수정했다. canonical 입력 표기 수정·구조 원칙 권고·정확 수치 보류를 구분하며 ADR-082는 아직 미채택이다.
[격리 SQL 계획](../docs/design/workflow-receipt-storage/sql-verification-plan.md)은 향후 기술 실험 범위만 제안한다. 이번에는 source/fixture 기반 순수 함수·DTO 관측과 문서 작업만 수행했다.
새 SQL/DDL/업무 코드·정책 채택/운영 활성화는 없고 ADR-080/081·legacy hash/key·원 receipt를 유지한다.

## ADR-082 요청 예산·경계 검토

[예산 검토](../docs/design/workflow-request-budget-review.md)·[기록](WORKFLOW_REQUEST_BUDGET_REVIEW.md)을 읽는다.
200자/UTF8 bytes·map 개수·wire body/depth는 별도 조건이다. 기존 schema/synthetic JSON 측정은 실제 caller/HTTP/decoder 메모리·업무 수용이 아니다.
ADR-082 채택은 명시 결정 대기이며 정확 수치는 후보다. 새 업무/SQL·codec/runtime·운영 활성화 없이 ADR-080/081·legacy/hash/key를 유지한다.
