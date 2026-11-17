# Book Use Case 카드

상태: **구현 전 검토안**. [공통 기준](README.md)의 actor·Result·오류·snapshot·멱등/Tx·수명 규칙을 적용한다.
현재 public API와 Core 동작을 기반으로 한 Go 명세 후보이며 새 타입/endpoint가 구현됐다는 뜻은 아니다.
모든 수용 조건은 후속 검증 계획이다. [Domain 카드](../account-book-domain.md)와 함께 리뷰한다.

## CreateBook

구현 범위·Core 차이·필수 수용 기준은 [CreateBook 착수 검토](../book-create-implementation.md)를 함께 읽는다.

| 항목 | 상세 |
|---|---|
| 목적·소유 | 현재 ACTIVE Account 아래 독립 복원 경계 생성. TradingRecord Application |
| Command 후보 | CreateBookCommand: actor/owner scope, AccountID, DisplayName, ProductFamily, PositionMode, SettlementAsset, ReviewTimezone, IdempotencyKey |
| 입력 출처 | AccountID는 path tradingAccountId, 업무 속성은 CreateTradingBookRequest body, key header. owner/venue·새 ID/시각/상태는 body에서 받지 않음 |
| Result 후보 | BookView 또는 같은 의미의 CreateBookResult. 최초 Book ID와 허용된 현재 값. 공개 displayName/pointer 차이는 API 단계에서 확정 |
| public 매핑 | POST /trading-accounts/{tradingAccountId}/books → TradingBook, 201 |
| 전제·Guard | 현재 owner의 ACTIVE parent, tombstone 없음, BINANCE+LINEAR_PERPETUAL+ONE_WAY+USDT, 허용 이름/IANA zone |
| 상태 변경 | parent에서 account/owner/venue 계승, 새 Book ACTIVE/generation 0/version 0·pointer 없음 + 멱등 mapping |
| Port 후보 | parent command Load/Guard, Book Insert·replay load, idempotency claim/complete, ID/Now·Tx 능력. Analysis/Compute 호출 없음 |

### 실행·원자성

1. actor/key/입력을 검증하고 scope를 찾는다. parent 탐색 조회는 최종 권한/ACTIVE 증명이 아니다.
2. 같은 business Tx에서 request fence를 먼저 확보한 뒤 검증 carrier/Account scope lock 아래 parent owner/venue/status/tombstone을 재검증한다.
   fence 단계에서는 fingerprint conflict/replay를 노출하지 않는다. Core의 현재 생성은 ARCHIVED parent도 거절한다.
3. 현재 Guard 확인 뒤 owner+createTradingBook+key와 fingerprint(accountId decimal, name 원문, productFamily.name, positionMode.name,
   settlementAsset.name, zone 원문)를 같은 Tx의 claim/비교에 사용한다. parent ID는 body가 아닌 path에서 온다.
4. replay는 기존 Book owner/parent 관계와 현재 parent/Book 상태를 다시 확인한다. 현재 Core는 ACTIVE Book만 replay하며
   parent 삭제/보관도 성공으로 재활성화하지 않는다. 같은 key라도 다른 accountId/zone/name은 payload 충돌이다.
5. 신규면 명시 ID/시각·parent 값으로 Book.New, Book Insert와 멱등 mapping complete를 같은 Tx에 저장한다.
   ID 발급은 공통 제약대로 준비하며 현 allocator를 이 Tx 안에서 호출하지 않는다.
6. commit 성공 뒤 Result를 반환한다. 실패하면 Book/mapping 전체 rollback. parent를 변경하거나 새 Analysis/Import를 만들지 않는다.

Book.New parent 인자는 현 Account Aggregate를 우선 유지하는 검토안이다. 그 snapshot만으로 DB Guard를 대체하지 않는다.
Go에만 있던 parent createdAt 비교는 [격리 구현](../../../engineering/BOOK_CREATION_VERIFICATION.md)에서 제거하고 자기 시각 불변식은 유지했다.
metadata precision/zone catalog·원문 fingerprint는 별도 호환성 gate다. latest pointers는 새 Book 생성 시 없음이며,
NULL/omitted wire 규칙을 임의로 정하지 않는다.

오류는 hidden parent, owned 삭제/현재 archive, 이름/조합/zone 입력, key 충돌, 의존 실패/저장 이상·UNKNOWN으로 구분한다.
Core의 invalid IANA는 REVIEW_TIMEZONE_INVALID/422 관측이 있으며 일반 입력/상태의 정확한 공개 매핑은 API 단계에서 대조한다.
201은 짧은 생성 command의 commit 성공이다. request 취소/응답 유실은 같은 key로 복구하며 durable 계산 취소 기능은 없다.

### 수용 조건·미확정

- 다른 owner parent·불일치 체인·미지원 조합/zone은 새 Book/mapping 없이 실패한다.
- 같은 owner/key/입력 동시 요청은 한 Book만 만든다. key가 같아도 다른 parent·이름·zone이면 conflict다.
- 삭제가 parent fence를 먼저 잡으면 대기 중 생성은 차단된다. 생성이 먼저 commit되면 후속 삭제 count/checklist에 포함된다.
- replay/응답 유실·rollback/UNKNOWN 때 새 identity를 만들지 않는다. 사전 ID 예약 gap은 허용할 수 있으나 접수로 기록하지 않는다.
- 추적 근거: TR-I01/02/15·공통 API 멱등성. 생성/경합 상세 사례는 추가 기술 검증이며 새 정본 Scenario ID는 후속이다.
- 남은 결정: 생성 replay/삭제의 archive 의미·public 오류 선언, catalog/precision/ID 발급, 최종 scope/멱등 lock 순서·DB 인계. metadata read의 ADR-083 채택을 생성/replay에 확대하지 않는다.

## GetBook

[ADR-083 채택 정책](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)은 ACTIVE/ARCHIVED parent/Book metadata Get/List만 채택했다. 아래 착수 당시 Core/Go 관측·채택 정책과 후속 격리 구현/검증·남은 HTTP/consumer를 구분한다.

| 항목 | 상세 |
|---|---|
| 목적·소유 | owner의 현재 접근 가능한 Book metadata 조회. TradingRecord query |
| Query 후보 | GetBookQuery: actor/owner scope, BookID. client parent/owner를 신뢰하지 않음 |
| Result 후보 | BookView. Account/Book Domain 객체·Revision/Analysis 본체 없이 조회 값 |
| public 매핑 | GET /trading-books/{tradingBookId} → TradingBook, 200 |
| 전제·Guard | Book owner·AccountID/owner/venue chain 일치, parent/Book tombstone·lifecycle 현재성 |
| 상태 변경·Port | 없음. BookReader 단일 statement의 parent+Book+owner-scoped tombstone projection |

현재 Core는 Book 또는 parent non-ACTIVE를 410으로 처리한다. 착수 당시 Go는 ARCHIVED Book/parent를 보류했으나 후속 ADR-083에 따라 metadata Get/List를 [격리 구현·검증](../../../engineering/BOOK_METADATA_VERIFICATION.md)했다. ADR-074/075 전체는 DRAFT다.
이 차이를 부재나 삭제 완료와 동일하게 취급하지 않고 채택한 metadata 범위의 후속 구현/정확한 mapping을 검증한다.
상위가 없거나 관계/저장 상태가 손상된 경우와 단순 foreign/absent도 내부 원인을 구분하되 정보를 누출하지 않는다.

현 단건의 같은 statement snapshot을 유지하는 방향이다. pointer가 필요하면 동일 owner/Book·공개 완료·정본의
nullable 의미를 만족하는 bounded projection을 설계한다. Analysis 저장소를 Record가 직접 조회하는 의존을 만들지 않는다.
Query는 Book Store·ID/멱등 key·Compute/Storage를 쓰지 않고 request ctx를 따른다. 이미 시작한 조회 철회 한계는 공통 기준이다.

### 수용 조건·미확정

- 정책 목표는 own ACTIVE/ARCHIVED Book과 유효 ACTIVE/ARCHIVED parent의 metadata 허용이다. foreign/absent는 같은 hidden NotFound를 유지하며 격리 read matrix는 검증했고 실제 HTTP/consumer 수용은 별도다.
- parent/Book 삭제 commit 이후 시작된 정상 조회는 차단된다. generation/owner/venue 불일치는 성공 metadata가 아니다.
- ARCHIVED metadata는 삭제 오류가 아니다. DB/authority 장애를 빈 Book/NotFound로 감추지 않고 request 취소와 dependency failure를 구분한다.
- public displayName/latest pointers·nil/omitted는 승인 schema에 맞추며 현재 projection을 직접 JSON 응답으로 쓰지 않는다.
- 추적: TR-ACC-AUTH-002(타 owner Book 숨김), TR-I01/15. 새 pointer/일관성 기술 사례는 후속 검증이다.
- metadata archive 정책은 ADR-083으로 확정됐다. 내부 auth/GET 계약, pointer 조회·소유권/공개 기준, public DTO 차이·baseline과 실제 구현/수용은 남아 있다.

## ListBooks

[착수 범위·채택 metadata·Reader/SQL·수용 계획](../book-list-implementation.md)을 함께 읽는다. archive metadata는 ADR-083으로 확정됐고 실제 목록은 격리 구현/검증했고 HTTP/권위·Core/consumer 수용은 별도다.

| 항목 | 상세 |
|---|---|
| 목적·소유 | 하나의 owner Account 아래 Book metadata page 조회. TradingRecord query |
| Query 후보 | ListBooksQuery: actor/owner scope, AccountID, Page, Size |
| 입력 출처 | parent AccountID는 path, page/size query(기본 0/20, page>=0, size 1~100), actor 검증 경로 |
| Result 후보 | BookPage: bounded BookView items, page, size, total |
| public 매핑 | GET /trading-accounts/{tradingAccountId}/books → TradingBookPage, 200 |
| 전제·Guard | parent owner·가시성 확인. foreign/absent parent를 성공 빈 목록으로 숨기지 않음 |
| 상태 변경·Port | 없음. parent Guard와 목록/count를 같은 snapshot으로 얻는 bounded BookReader 능력 후보 |

**현재 Core 관측**: parent DELETION_PENDING/DELETION_FAILED만 거절하므로 ARCHIVED parent는 통과한다.
Book SQL은 ACTIVE만 포함한다. 이는 GetBook의 ACTIVE parent 요구와 다르며 Go의 새 정책으로 그대로 확정하지 않는다.
**채택 방향**은 ADR-083의 GetBook/ListBooks metadata 동일성이다. ACTIVE/ARCHIVED parent/Book의 metadata만 허용하고 ADR-074 전체·grant/신규 생성/생성 replay를 자동 허용하지 않는다. SQL·격리 DB/회귀는 위 검증 기록을 따르고 실제 Core/consumer·HTTP 수용 완료로 확대하지 않는다.

parent/tombstone·items·total의 동일 statement snapshot 안을 권장한다. 같은 owner/parent/가시성 조건을
items와 total에 적용한다. page 범위 밖과 Book 0개여도 parent 오류와 정상 []를 구분하며 total을 잃지 않는다.
순서는 기존 createdAt DESC,id DESC 유지 권장, page 계산 overflow는 거절한다. 별도 요청 간 데이터 동결은 없다.
일반 FOR UPDATE·전체 Aggregate 복원·멱등 claim·외부 Compute/Storage I/O 없이 request ctx에서 종료한다.

### 수용 조건·미확정

- foreign/absent parent는 hidden 오류, own 허용 parent/Book 없음은 []·total 0이다.
- items/total 어느 쪽에도 다른 owner/Account·삭제 대상이 섞이지 않는다. 빈/범위 밖 page와 동일 시각 정렬을 검증한다.
- 삭제/동시 생성 중 parent 검사·항목/count가 서로 다른 snapshot으로 어긋나지 않는다.
- ACTIVE/ARCHIVED parent×Book 네 조합의 목록/단건 성공과 삭제 우선권을 일관되게 검증한다. 정책과 해당 격리 검증은 완료했으며 실제 HTTP/consumer·전체 writer 수용은 별도다.
- 추적 근거: TR-I01/15·공개 page 계약. AUTH-002의 존재 숨김 원칙과 목록 전용 추가 사례를 구분한다.
- archive metadata 허용 상태는 ADR-083으로 확정됐다. 남은 조건은 same-statement SQL/성능·offset 예산, 내부 list/오류 계약·DTO pointer와 실제 구현/수용이다.

## DeleteBook

| 항목 | 상세 |
|---|---|
| 목적·caller·소유 | 한 Book subtree 접근을 차단하고 삭제 접수. Workflow Application이 Record/Analysis lifecycle 조율 |
| Command 후보 | DeleteBookCommand: actor/owner scope, BookID, IdempotencyKey. 임의 target/scope body 없음 |
| 입력 출처 | actor 검증 경로, path tradingBookId, key header. parent는 저장 관계에서 탐색 |
| Result 후보 | DeletionView: 최초 request identity와 현재 상태·count·진행. 기존 Account나 다른 Book 삭제 결과가 아님 |
| public 매핑 | DELETE /trading-books/{tradingBookId} → DeletionRequest, 202 |
| 신규 접수 전제 | owner/Account→Book chain·현재 Guard 일치. Core는 ACTIVE parent + ACTIVE Book만 허용 |
| 상태 변경 | Book scope 차단·generation/tombstone·삭제 request/count/checklist·Analysis 차단/취소 의도·mapping 같은 Tx |
| Port 후보 | Workflow Tx, Record Book 삭제 접수/기존 request capability, Analysis lifecycle capability. 범용 Store.Delete 아님 |

### 실행·원자성·replay

1. actor/key/target을 검증하고 owner+deleteTradingBook+key, fingerprint(bookId decimal)을 고정한다.
2. 초기 owner-filtered Book/control 관계 탐색은 최종 접근 판정이 아니다. committed read-only replay는 control 조회로 분리한다.
   신규/mutating 경로는 같은 Tx에서 request fence→검증 carrier→Account→Book 순서로 잠그고
   parent/Book 또는 정당한 control 권한을 재검증한 뒤 semantic claim을 판정한다.
3. 같은 key는 검증된 owner/target/scope의 기존 삭제 request를 반환한다. 대상이 차단/물리 purge됐어도
   정당한 control replay를 normal resource 조회의 ACTIVE 조건으로 막지 않는다. 새 generation/체크리스트를 만들지 않는다.
4. 신규 접수는 영향 Book subtree를 fence 아래 고정하고 Record 상태·generation/tombstone·request·count/checklist와
   Analysis 차단/취소 의도·mapping을 한 Tx에 저장한다. 정확한 target 고정에는 child 생성/발행/purge의 같은 fence 참여가 필요하다.
5. commit 뒤 Result와 202로 접수 의미를 반환한다. Worker가 독립 lease/checkpoint로 외부 취소·purge/부재 검증을 재개한다.

현재 Core는 claim을 먼저 하므로 Book purge 뒤에도 mapping으로 replay할 수 있다. 통합 잠금 후보도 **기존 삭제 request로
parent scope를 안전하게 해석하는 제어 경로**를 포함해야 한다. purge된 Book을 정상 Store.LoadByID로만 찾으면 그 경로가 막힌다.
보존 mapping/request의 owner/target/parent provenance를 검증하는 저장 계약을 상세화하며 임의 client parent나 authority 우회를 쓰지 않는다.

부모 Account·다른 Book을 보존한다. Raw-only 삭제와 달리 이 scope의 Ledger/Analysis도 삭제 대상이다.
Account 삭제와 동시에/이미 시작된 child 삭제가 겹치면 차단을 유지하면서 request/generation/checklist 중복 진행을 해결해야 한다.
새 key가 기존 terminal FAILED를 자동 재개하거나 같은 request를 COMPLETED로 덮어쓰지 않는다. remediation은 별도 계약이다.

DB 오류·Analysis 참여 실패면 전체 rollback, UNKNOWN이면 같은 key와 control 상태로 복구한다.
202 후 브라우저 abort는 purge 취소가 아니며 기존 결과를 복구하지 않는다. 외부 Compute/Storage I/O는 접수 Tx 밖이다.
ARCHIVED Book/parent 삭제 허용 여부·지워진 parent 아래 기존 Book deletion replay의 범위는 후속 context/저장 검토로 남긴다.

### 수용 조건·미확정

- Record 차단 성공 후 Analysis/DB 실패면 Book 상태·generation/tombstone·request/count/checklist·mapping 전부 rollback된다.
- 삭제 선행이면 새 실행/늦은 결과 발행 차단, 발행 선행이면 새 결과가 요청 시점 scope 계획에 포함된다.
- 같은 key 동시/반복과 Book row purge 뒤 replay는 같은 request/state다. generation 증분·완료 항목 작업은 중복 실행하지 않는다.
- Book subtree만 purge하고 parent/다른 Book 보존. 외부 취소 접수/TTL만으로 실제 purge 완료라 하지 않는다.
- 추적: TR-ACC-DELETE-006(장부 삭제), 011(중복), 012(실패), 013(늦은 결과), TR-I14/15/16/19/24.
- 남은 결정: archive 삭제·부모/자식 요청 overlap, purge 뒤 parent provenance/control lock, 최종 SQL·inventory·remediation·public 410.
