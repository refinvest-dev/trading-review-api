# Account·Book Use Case 상세 검토안

상태: **구현 전 설계 검토안**. 기존 8개 업무의 의미를 구체화하며 새 기능/업무 코드·API wire·DDL을 추가하지 않는다.
context의 채택 계약, Core/Go의 관측, 이번 권장안을 구분한다. 앞선 문서/코드 PR의 merge를 설계 승인으로 확대하지 않는다.
검토일 2026-11-09. Go 기준 `b234f3b53dcba8433f5a74958997f9f2070045ed`, context `8aaebfd638bec8c6463250436fe41dd1acb42865`, Core `38a804392af4f83f748da204f0265c4f8fc60215`.

## 읽기와 범위

1. [Domain 카드](../account-book-domain.md): Account/Book 책임·불변식·기존 모델 차이.
2. 이 문서: 공통 입력·Result·권한·멱등/Tx·오류/취소·미확정 사항.
3. [Account 4개 카드](accounts.md): CreateAccount, GetAccount, ListAccounts, DeleteAccount.
4. [Book 4개 카드](books.md): CreateBook, GetBook, ListBooks, DeleteBook.
5. [API 필드/adapter 매핑](../account-book-api-mapping.md)과 연결된 context DRAFT: public/internal 필드·status/error·nullable/header 검토안.
6. 다음 작업: 실제 저장/Guard·잠금·멱등/삭제 control·ID/metadata·인계 명세. 위 카드/초안 작성은 정책 채택·구현 승인이 아니다.

아래 path/status는 **현재 Web→Core public surface**다. Core→Go 내부 path/인증 req/res는 별도 설계 대상이다.
ADR-074의 두 GET/인증 draft를 create/list/delete 내부 계약으로 확대하지 않는다. Rename/Archive·범용 Update·
client expectedVersion·새 cursor/CancelDeletion endpoint는 이번 8개에 추가하지 않는다.

| Go 검토 이름 | 정본 operationId | public 성공 | 소유 Application |
|---|---|---|---|
| CreateAccount | createTradingAccount | POST /trading-accounts → 201 | TradingRecord |
| GetAccount | getTradingAccount | GET /trading-accounts/{tradingAccountId} → 200 | TradingRecord |
| ListAccounts | listTradingAccounts | GET /trading-accounts → 200 page | TradingRecord |
| DeleteAccount | deleteTradingAccount | DELETE /trading-accounts/{tradingAccountId} → 202 | Workflow + 모듈 lifecycle |
| CreateBook | createTradingBook | POST /trading-accounts/{tradingAccountId}/books → 201 | TradingRecord |
| GetBook | getTradingBook | GET /trading-books/{tradingBookId} → 200 | TradingRecord |
| ListBooks | listTradingBooks | GET /trading-accounts/{tradingAccountId}/books → 200 page | TradingRecord |
| DeleteBook | deleteTradingBook | DELETE /trading-books/{tradingBookId} → 202 | Workflow + 모듈 lifecycle |

## Command/Query·Result와 Go 형식

기본 호출은 `Execute(ctx, Command/Query) (Result, error)`다. ctx는 첫 인자이며 취소/deadline/trace 수명이다.
작업별 필드 표는 의미 명세다. exported Actor가 인증 증명이라는 뜻이나 모든 이름의 Go struct/포트가
이미 존재한다는 뜻이 아니다. 현재 generic ownerquery.Request의 후속 이름/매핑도 구현 전 검토 대상이다.

| 공통 값 | 출처·의미 | 넣지 않는 것 |
|---|---|---|
| actor/owner scope | 서비스 인증·서명된 위임·필요한 현재 authority 검증을 통과한 경로에서 공급 | client ownerId, cookie/raw JWT, 호출자가 임의 조립한 인증 증명 |
| AccountID/BookID | path를 무손실 parse한 식별자. 공개/모듈 contract는 string 가능, 내부는 소유 typed ID | float64 경유·다른 ID로 cast·source account UID |
| IdempotencyKey | command의 검증된 header 값. 의미는 owner+기존 operationId+key | Compute key·생성 ID·trace ID의 대용 |
| 업무 값 | request body/query를 명시 변환. 원문/enum 의미 보존 | HTTP Request·pgx.Tx·Persistence row·Domain Aggregate |

Result는 성공 데이터/조회 값/삭제 접수의 의미만 반환한다. HTTP status/header·error envelope·공개 문구·
driver 오류·mutable Aggregate를 넣지 않는다. error가 있으면 성공 Result는 사용하지 않는다. Result 이름의
동일 shape만 맞추는 wrapper를 강제하지 않으며 실제 소비자가 같으면 다음 값 모델을 직접 재사용할 수 있다.

| Result 값 후보 | 필요한 의미 | API 변환 주의 |
|---|---|---|
| AccountView | id, venue, displayName, status, createdAt | owner/generation/version·내부 오류 노출 없음 |
| BookView | id, accountId, venue, displayName, productFamily, positionMode, settlementAsset, reviewTimezone, status, createdAt; 공개 pointer 의미는 후속 확정 | public Book schema에는 displayName이 없고 nullable latest pointers는 있음. 현재 Go projection/Domain Snapshot을 응답 완성본으로 간주하지 않음 |
| AccountPage/BookPage | bounded items, page, size, total | page/size 기본값과 빈 [] 유지. 무제한 배열·nil→null 방지 |
| DeletionView | request ID/target/scope/state, 요청 시점 count, revokedAt/요청·갱신·완료 시각, component/backup 상태, safe failure/retryable | 접수/진행/완료 구분. owner 검증용 값·generation은 내부 필요와 public schema 구분. object/key/locator 노출 없음 |

C/Q/Result는 실제 소비자 기준 inbound port 또는 동일 의미의 공개 contract가 소유한다.
모듈 외부 contract는 nested Domain을 import하지 않는다. 모든 Use Case interface를 강제하지 않으며
작은 소비자 interface/함수 주입을 허용한다. 상세 기준은 [28번](../../architecture/28-usecase-api-boundaries.md)이다.

## 공통 권한·Guard·읽기 일관성

Core/Gateway의 브라우저 인증/CSRF와 Go의 서비스/사용자 위임 검증은 구분한다. 인증 실패 요청은
업무 실행/멱등 claim 전에 거절한다. Go Application은 owner와 현재 Account→Book 관계·tombstone·
scope status/generation을 확인한다. Member row/FK·과거 승인·ID를 안다는 사실은 권한 증명이 아니다.
최상위 Account 생성에는 기존 Account fence가 없으므로 Member 차단/탈퇴와 생성의 연계는 별도 미확정 gate다.

Query는 projection을 반환하며 Aggregate를 복원/수정하거나 job을 접수하지 않는다. command를 위한 Aggregate
로드는 Store 책임이다. 새 목록을 기존 단건 Reader와 똑같은 메서드로 억지 통합하지 않는다.
일반 조회에 FOR UPDATE를 강제하지 않는다. **권장안은 단건의 기존 단일 statement 원칙을 목록에도 적용해**
parent/Guard·items·total을 같은 statement snapshot에서 판정하는 것이다. 실제 SQL/성능 검증은 후속이다.
`COUNT(*) OVER()`만으로 구현해 빈 page의 total을 잃지 않으며, 범위 밖 page도 []와 실제 total을 반환한다.

현재 Core JPA 목록은 items/count가 별도 SELECT일 수 있고 parent 확인도 별도다. `@Transactional(readOnly=true)`만으로
그 셋의 동일 snapshot이 보장됐다고 가정하지 않는다. `createdAt DESC, id DESC`의 기존 순서는 유지 권장안이다.
page>=0, size 1~100, 기본 page 0/size 20을 보존하고 page*size는 checked 연산한다. 새 임의 page 상한을
설계 없이 추가하지 않는다. page 요청 사이의 데이터 변경까지 동결하는 cursor/snapshot 계약은 추가하지 않는다.

삭제 commit 뒤 새 정상 접근/발행은 차단한다. 이미 시작한 조회의 snapshot/응답 철회는 별도 lifecycle 정책이며
모든 in-flight 응답을 DB Guard만으로 회수한다고 주장하지 않는다. archive 비대칭은 아래 미확정 표를 따른다.

## Command의 멱등성과 저장·잠금

키는 정본대로 ASCII `[A-Za-z0-9._~-]` 1~128자, owner+operationId scope다. 같은 key/같은 의미 입력은
최초 resource와 현재 허용 상태, 다른 payload는 IDEMPOTENCY_PAYLOAD_CONFLICT다. replay도 인증/현재 접근 정책을
검사한다. transport record 최소 24시간과 Aggregate 수명 mapping·deletion ledger의 정본 보관 규칙을 보존한다.
새 key라고 같은 업무 resource를 무조건 만들어도 된다는 뜻은 아니다. 삭제는 scope/generation uniqueness도 확인한다.

아래 fingerprint는 **현재 Core 구현의 호환성 기준**이다. Go 이관 전에 정본 계약/vector로 대조·명시해야 하며
canonical JSON·단순 문자열 join·Go struct 직렬화로 교체하지 않는다.

| operationId | fingerprint에 들어가는 순서 |
|---|---|
| createTradingAccount | venue.name, displayName 원문 |
| createTradingBook | accountId의 decimal 문자열, displayName 원문, productFamily.name, positionMode.name, settlementAsset.name, reviewTimezone 원문 |
| deleteTradingAccount | accountId의 decimal 문자열 |
| deleteTradingBook | bookId의 decimal 문자열 |

각 part의 UTF-8 byte 길이를 ASCII decimal → NUL 1byte → 해당 UTF-8 bytes 순으로 누적한 SHA-256 hex다.
키·actor·trace·clock·새 resource ID는 이 payload fingerprint에 넣지 않는다. owner/operation은 namespace다.
키 형식·의미 입력 검증은 공유할 수 있지만 인가 오류/존재 정보의 노출 순서는 API 보안 설계로 확인한다.

**DB 작업 권장 순서**: 인증/operation·읽기 preflight → 동일 business Tx의 request fence → 검증 carrier와
Account→Book scope 안정 잠금·현재 Guard → semantic claim/비교 → 신규 변경 또는 replay 확인 → mapping/결과 저장 → commit.
[통합 IT-T01](../importing-decisions.md#it-t01--공통-잠금-우선안-정합화)을 따른다. Account 생성은 기존 parent/carrier가 없어 새 carrier와 원자 초기화한다.
이는 최종 SQL 채택이 아니라 [13번](../../architecture/13-locking-publication.md)을 확장하는 후보로, 기존 claim 순서를
그대로 복사하지 않는다. 같은 namespace/key로 서로 다른 parent를 가리키는 요청도 각자의 scope와 payload를
확인하고 하나만 성공/다른 요청은 conflict해야 한다. scope/멱등/삭제 request·worker·bulk writer 전체 lock graph 검증이 필요하다.

새 ID는 Snowflake를 사용하되 발급 방식은 별도 검토다. 현 durable allocator는 business Runner 안에서 호출할 수 없다.
따라서 카드의 "신규일 때 ID 발급"을 literal 한 Tx 내부 호출로 구현하지 않는다. 후보 ID를 사전 발급하면 replay/rollback의
unused gap을 허용하고, 불필요 발급을 피하는 조회를 두어도 최종 Tx claim/Guard 검증은 생략하지 않는다.
ID를 예약했음은 접수가 아니다. allocator 최종 선택/발급 시점은 저장 상세 명세 gate로 남긴다.

짧은 command와 삭제 접수는 결과/차단·멱등 mapping이 같은 실제 DB Tx에 commit돼야 성공이다.
교차 삭제는 Workflow가 Tx를 열고 모듈 capability가 참여하며 별도 commit·pool fallback·중첩 Tx를 금지한다.
Compute/Storage/Member authority RPC는 DB Tx 밖에서 수행한다. 외부 검증 snapshot이 DB 잠금 사이에 철회되는
Member race는 별도 protocol 없이 해결됐다고 가정하지 않는다. prototype fixture 성공과 production authority를 구분한다.

## 실패·timeout·취소·trace

| 상황 | Use Case 의미와 처리 |
|---|---|
| malformed/key/page/ID 입력 | 기존 REQUEST_INVALID/IDEMPOTENCY_KEY_INVALID 등 입력 의미로 실패. 새 resource·영속 claim 없음 |
| absent/foreign | owner 범위를 기준으로 같은 hidden NotFound. 다른 owner의 metadata/count/삭제 상태 노출 없음 |
| owner가 삭제한 대상 | 정본 tombstone 보관 중 RESOURCE_DELETED. 삭제 request replay/제어 조회는 별도 권한 경로 |
| key payload 충돌 | 기존 409 IDEMPOTENCY_PAYLOAD_CONFLICT 의미. 원문 fingerprint/payload는 응답·로그에 넣지 않음 |
| semantic 입력·상태·CAS | 기존 taxonomy를 대조. driver unique/affected rows 0을 곧바로 한 가지 공개 오류로 매핑하지 않음 |
| 권위/DB 장애 | dependency 실패와 absent를 구분. 자동 성공/NotFound·무조건 retryable로 변환하지 않음 |
| commit UNKNOWN/cleanup 오류 | DB 결과 불명확성 우선 보존. 같은 key/영속 상태 재조회로 복구; 새 key로 무작정 재실행하지 않음 |
| request 취소·budget 만료 | 미commit 작업은 rollback/cleanup 시도. commit 성공/불명확을 취소됐으니 미접수라고 표현하지 않음 |

Domain은 순수 오류, Application은 문맥/정합성 의미, adapter는 기존 ErrorResponse/status/message/traceId를 매핑한다.
HTTP Result에 status/error를 넣거나 err.Error()를 public message로 사용하지 않는다. Core의 현재 handler가
매번 새 UUID traceId를 만드는 동작은 분산 trace 연결의 증거가 아니다. Go/Core traceparent/tracestate 전파와
오류 traceId 상관관계, async deletion trace 연결을 설계하며 PII·이름·key·거래값을 baggage에 넣지 않는다.

Account/Book 생성은 장기 job이 없는 짧은 request다. 삭제는 짧은 접수 request와 장기 purge의 수명이 다르다.
접수 commit 뒤 브라우저 abort/HTTP timeout은 삭제 취소나 데이터 복구가 아니다. Worker는 영속 request/checkpoint로
재개하며 요청 ctx·사용자 JWT를 보관하지 않는다. request budget/DB timeout·worker lease·정본에 정의된 작업 deadline/
retry budget은 별도로 설계한다. 새 전체 deletion hard deadline·수치를 이 문서에서 발명하지 않는다.

## 발견 사항과 결정이 남은 항목

| 항목 | 관측/우려 | 권장안·확정 위치 |
|---|---|---|
| archive 목록/단건 | Core ListBooks는 ARCHIVED parent 허용 + ACTIVE Book만 목록. GetBook은 parent/Book non-ACTIVE 모두 410. Go 단건은 archive 보류 | 하나의 규칙으로 결정 필요. ADR-074 metadata 허용은 DRAFT이며 list/delete 의미까지 포함해 context에서 리뷰 |
| per-operation 오류 누락 | public createAccount/createBook/deleteAccount/deleteBook/listBooks 응답 목록에 410이 없지만 삭제 replay/parent 검사·삭제 상태 분기에서 발생 가능 | 전역 API 의미와 각 path schema의 차이를 후속 API 단계에서 정리. 이 카드로 status/오류를 새 채택하지 않음 |
| 목록 snapshot | 기존 parent/items/count 별도 조회와 삭제 경합 | 같은 statement projection·Guard·total 안 권장, 빈 page 포함 DB 검증 필요 |
| 삭제 replay | 정상 Guard를 무조건 먼저 적용하면 이미 차단된 대상의 동일 삭제 요청 replay가 410으로 막힘 | 검증된 owner/기존 scope의 deletion control 경로를 별도로 설계. 같은 request/state 반환, 정상 read 재허용 없음 |
| 삭제 overlapping scope | Account 삭제와 이미 진행 중 child Book 삭제·동일 scope 다른 key·기존 실패 remediation | generation/checklist/request uniqueness·완료 증거를 lifecycle/저장 명세에서 확정. 새 자동 취소/완료 병합 금지 |
| Core lock 순서 | CreateBook은 Account lock 후 claim, DeleteAccount/Book은 claim 후 scope lock | 전 경로의 순서/lock mode 재검토. 순서가 다르다는 사실만으로 재현 없는 deadlock 발생을 단정하지 않음 |
| 생성/replay 값 | Core는 최초 생성 bytes 대신 현재 허용된 resource 값을 반환 | replay의 identity 보존과 현재 상태를 명시. 재생성·과거 승인 재사용 없음 |
| DTO·값·ID | Book displayName/latest pointers, zone/Unicode/precision, Snowflake 발급 시점 | Domain 카드의 잔여 결정과 연결. 공개 변경은 context 우선 |
| 인증/trace | production 인증/authority·내부 command wire는 아직 없음 | 외부 인증·최종 owner 검증·철회 race·trace/error의 연결 검토, draft 활성화 없음 |

카드 작성 완료는 위 정책의 확정이나 runtime 구현 완료가 아니다. 다음 API 필드 매핑 단계에서 public 계약 차이·
신규 내부 계약 초안 범위를 정리한 뒤 저장/잠금·Acceptance를 구체화한다. 제품 정책은 context에서 리뷰/채택한다.

## 검증 계획과 근거

카드의 수용 조건은 **아직 실행하지 않은 계획**이다. 기존 context Scenario ID는 기존 뜻으로만 추적하고,
새 Account/Book 생성/페이지 경합 기술 사례는 별도 후보로 기록한다. 기존 AUTH-005(업로드)/006(Review)를
Account 생성 테스트의 정본 ID로 재명명하지 않는다. 공통 인증 원칙의 근거와 해당 기능의 실제 증적을 구분한다.
새 Scenario ID/정본 테스트 확장은 context 작업에서 한다.

- [context API](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_API.md),
  [public OpenAPI](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/openapi/core-api.yaml),
  [Acceptance](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_ACCEPTANCE.md)
- [서비스 경계](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_SERVICE_BOUNDARY.md),
  [저장 계약](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_REVIEW_PERSISTENCE.md),
  [lifecycle](https://github.com/refinvest-dev/context/blob/8aaebfd638bec8c6463250436fe41dd1acb42865/docs/TRADING_DATA_LIFECYCLE.md)
- [Core Account Use Cases](https://github.com/refinvest-dev/core-api/tree/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/account),
  [Core Book Use Cases](https://github.com/refinvest-dev/core-api/tree/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/book),
  [fingerprint/key/page](https://github.com/refinvest-dev/core-api/blob/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt)
- [Core pagination/claim SQL](https://github.com/refinvest-dev/core-api/tree/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence),
  [Go Account 단건](../../../internal/modules/tradingrecord/ownerread/internal/application/account/get.go)·[Book 단건](../../../internal/modules/tradingrecord/ownerread/internal/application/book/get.go),
  [현재 구현 상태](../../../engineering/IMPLEMENTATION_STATUS.md),
  [Tx ADR](../../adr/0001-transaction-bound-capabilities.md)
