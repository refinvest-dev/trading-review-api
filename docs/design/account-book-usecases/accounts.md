# Account Use Case 카드

상태: **구현 전 검토안**. [공통 기준](README.md)의 actor·Result·오류·snapshot·멱등/Tx·수명 규칙을 적용한다.
현재 public API와 Core 동작을 기반으로 한 Go 명세 후보이며 새 타입/endpoint가 구현됐다는 뜻은 아니다.
모든 수용 조건은 후속 검증 계획이다. [Domain 카드](../account-book-domain.md)와 함께 리뷰한다.

## CreateAccount

첫 구현의 source 대조·파일 책임·수용 기준과 미결 조건은 [착수 범위](../account-create-implementation.md)를 따른다.

| 항목 | 상세 |
|---|---|
| 목적·caller·소유 | 사용자 선언 Account container 생성. 초기 Core, 향후 Gateway를 거치는 검증된 사용자 요청. TradingRecord Application |
| Command 후보 | CreateAccountCommand: actor/owner scope, Venue, DisplayName, IdempotencyKey |
| 입력 출처 | actor는 검증 경로, venue/displayName은 body, key는 header. ID/status/generation/version/시각은 server 공급 |
| Result 후보 | AccountView 또는 같은 의미의 CreateAccountResult. id/venue/displayName/status/createdAt. replay도 같은 resource ID |
| public 매핑 | POST /trading-accounts, CreateTradingAccountRequest → 생성 결과 → TradingAccount, 201. 내부 Go path/schema 미정 |
| 전제·Guard | 현재 허용된 actor와 venue/name 입력. 기존 Account parent 없음. Member 차단/탈퇴와 생성 연계는 auth/lifecycle gate |
| 상태 변경 | 새 Account ACTIVE/generation 0/version 0, 새 멱등 mapping. Account 생성 자체가 Book/Import/Analysis를 만들지 않음 |
| Port 후보 | 필요한 Account Insert, command replay 조회, idempotency claim/complete, ID/Now 능력, 작은 Tx 실행 능력. 범용 Save/Update 불필요 |

### 실행·원자성

1. 인증 경로의 주체와 key·venue/name을 검증한다. 단순 Member FK lookup으로 권위를 대체하지 않는다.
2. owner+createTradingAccount+key와 기존 fingerprint(venue.name, displayName 원문)를 확정한다.
3. 짧은 DB Tx에서 멱등 claim을 직렬화한다. 신규면 명시 ID/시각으로 Domain.New 후 Account와 mapping을 함께 저장한다.
   ID 발급은 [공통 발급 제약](README.md)에 따라 Tx 밖에서 준비할 수 있다. replay에 새 ID가 예약돼도 resource를 만들지 않는다.
4. replay면 mapping의 owner/operation/fingerprint와 현재 Account·tombstone을 확인한다. Core는 ACTIVE/ARCHIVED를 반환하며
   삭제 중/삭제 뒤에는 410이다. 오래된 성공 response bytes를 그대로 돌려 현재 차단을 우회하지 않는다.
5. commit 성공 뒤 Result를 반환한다. 실패하면 Account/mapping 모두 rollback. UNKNOWN은 같은 key로 영속 상태를 확인한다.

외부 Compute/Storage I/O와 durable job은 없다. request ctx 취소/timeout은 미commit Tx cleanup 대상이며,
commit 후 응답 유실은 생성 취소가 아니다. 재시도는 같은 key/같은 입력으로 최초 identity를 복구한다.
오류는 key/입력, payload 충돌, 현재 권위, 삭제된 replay, 저장 이상/DB 의존 실패·UNKNOWN을 구분한다.
각 public status와 미기재 410은 API 상세 매핑에서 context와 맞춘다.

### 수용 조건·미확정

- 같은 owner/key/입력의 동시 요청은 한 Account와 mapping만 생성한다. 같은 key 다른 입력은 conflict, 다른 owner/operation은 격리한다.
- 입력/인증·DB 실패가 영속 미완성 mapping이나 Account만 남기지 않는다. ID gap은 생성 성공 증거가 아니다.
- replay의 삭제 차단·ARCHIVED 처리·입력 원문과 fingerprint Unicode 차이를 확인한다.
- 응답 유실/commit UNKNOWN 때 새 key로 중복 생성하지 않는다. 기존 무관 Account/Member는 수정하지 않는다.
- 추적 근거: TR-I01, 공통 API 멱등성·CSRF 원칙. 생성 고유 동시성/실패 사례의 정본 Scenario ID는 후속 정의 대상이다.
- 남은 결정: Member lifecycle race, metadata precision/이름 경계, ID 발급 방식/시점·인계, public 오류 목록 보완.

## GetAccount

| 항목 | 상세 |
|---|---|
| 목적·소유 | 현재 owner가 허용된 Account metadata 조회. TradingRecord query |
| Query 후보 | GetAccountQuery: actor/owner scope, AccountID. key·client version 없음 |
| 입력 출처 | 검증된 actor + path tradingAccountId. client ownerId는 받지 않음 |
| Result 후보 | AccountView. Aggregate/Snapshot/Member entity를 반환하지 않음 |
| public 매핑 | GET /trading-accounts/{tradingAccountId} → TradingAccount, 200 |
| 전제·Guard | 같은 owner, 유효 Account/lifecycle, owner scope tombstone 없음. 현재 Core/Go는 ARCHIVED Account metadata 허용 |
| 상태 변경·Port | 없음. AccountReader의 owner-filtered 단건 snapshot/projection. command Store·ID 발급 없음 |

단일 statement에서 owner-filtered Account/tombstone을 보고 정책을 판정하는 현 Go 접근을 유지하는 방향이다.
없거나 foreign이면 같은 NotFound, owned 삭제·유효 tombstone이면 ResourceDeleted다. 저장 이상·DB/권위 장애를
NotFound로 바꾸지 않는다. ARCHIVED 허용을 Book child admission/권한 grant 허용으로 재사용하지 않는다.
조회는 bounded request ctx에 참여하며 일반 FOR UPDATE·job·멱등 claim·외부 Compute/Storage 호출이 없다.
현재 기술 Runner가 read scope를 제공하는 것과 Query가 업무 상태를 쓰는 것은 별개다.

### 수용 조건·미확정

- own ACTIVE/ARCHIVED는 허용된 필드만 반환하고 foreign/absent는 존재 정보가 같은 오류다.
- 삭제 commit 후 시작한 조회는 정상 Account를 반환하지 않는다. in-flight snapshot 철회는 별도 정책이다.
- zero/잘못된 ID, 저장 lifecycle/generation 손상, DB 취소/장애를 올바르게 구분한다.
- 추적 근거: TR-I01/15, 공통 owner 접근 원칙. Account 단건은 AUTH-002(Book)의 직접 실행 증적으로 표시하지 않는다.
- 남은 결정: production actor/authority 연결, 내부 GET DRAFT 채택·오류/trace, 실제 DB baseline. 기존 ownerquery와 의미별 Query 매핑은 후속이다.

## ListAccounts

[ListAccounts 범위·Reader/SQL·수용 기준](../account-list-implementation.md)과 [격리 구현/실제 검증](../../../engineering/ACCOUNT_LIST_VERIFICATION.md)을 함께 읽는다. HTTP·실제 authority·운영 연결은 별도다.

| 항목 | 상세 |
|---|---|
| 목적·소유 | owner의 접근 가능한 Account metadata를 bounded page로 조회. TradingRecord query |
| Query 후보 | ListAccountsQuery: actor/owner scope, Page, Size. 이름 검색·임의 sort·cursor는 없음 |
| 입력 출처 | actor는 검증 경로, page/size는 query. 기본 0/20, page>=0·size 1~100 |
| Result 후보 | AccountPage: AccountView items, page, size, total. 없음/범위 밖 page는 [] |
| public 매핑 | GET /trading-accounts → TradingAccountPage, 200 |
| 전제·Guard | owner-filtered Account. Core 목록은 ACTIVE/ARCHIVED만 포함. 삭제/tombstone 대상 제외 의미를 같은 snapshot에서 검증 |
| 상태 변경·Port | 없음. bounded AccountReader List projection. Aggregate 전체 로드/Store/멱등 key/ID 발급 없음 |

**권장안**은 같은 statement에서 동일 owner/가시성 조건의 items·total을 계산하고 기존 createdAt DESC,id DESC를 유지하는 것이다.
필터를 items에만 적용해 total에 foreign/삭제 대상을 섞지 않는다. total을 현재 page 개수로 대신하지 않는다.
page*size overflow를 검사하고, 큰 offset의 허용/예산은 성능 검증에서 다룬다. 임의 새 cap/cursor는 추가하지 않는다.
query의 request timeout은 조회만 끝내며 사용자 데이터/장기 작업을 취소하지 않는다. 페이지 간 동결은 보장하지 않는다.

### 수용 조건·미확정

- 다른 owner·삭제 대상이 items/total에 모두 없고 Account ARCHIVED 필터는 단건의 기존 의미와 일치한다.
- 빈 목록·범위 밖 page에서도 total 정확, items는 []. 같은 createdAt의 항목도 ID tie-break로 안정 정렬한다.
- 동시 생성/삭제 때 한 응답의 items/total은 같은 snapshot이다. 다른 page 요청 사이 중복/이동은 고정 snapshot 보장으로 오인하지 않는다.
- invalid page/size/overflow는 거절하고 DB/authority failure를 빈 성공 목록으로 바꾸지 않는다.
- 추적 근거: TR-I01/15·공개 page 계약. 단일 snapshot·경합은 추가 기술 검증 계획이다.
- 남은 결정: SQL 계획/인덱스/대규모 offset 예산, 내부 list wire·공개 operation별 오류 선언, actor 연결.

## DeleteAccount

| 항목 | 상세 |
|---|---|
| 목적·caller·소유 | Account와 모든 Book subtree 접근을 차단하고 삭제를 접수. Workflow Application이 Record/Analysis lifecycle 조율 |
| Command 후보 | DeleteAccountCommand: actor/owner scope, AccountID, IdempotencyKey. 임의 target/scope body 없음 |
| 입력 출처 | actor 검증 경로, path tradingAccountId, key header |
| Result 후보 | DeletionView: 최초 deletion request identity와 현재 상태·요청 시점 count·component/backup 진행. purge 완료를 보장하는 결과가 아님 |
| public 매핑 | DELETE /trading-accounts/{tradingAccountId} → DeletionRequest, 202 |
| 신규 접수 전제 | owner 일치, Core는 ACTIVE 또는 ARCHIVED Account 허용. 현재 Guard 잠금과 scope-equivalent 기존 request 확인 |
| 상태 변경 | 차단·generation/tombstone·DeletionRequest·count/checklist·Analysis 취소/차단 의도·멱등 mapping을 같은 Tx에 기록 |
| Port 후보 | Workflow Tx, Record 삭제 접수/기존 request 조회 capability, Analysis lifecycle capability. Domain/Repository를 workflow에 노출하지 않음 |

### 실행·원자성·replay

1. actor/key/target을 확인하고 owner+deleteTradingAccount+key, fingerprint(accountId decimal)을 고정한다.
2. committed read-only replay는 control 조회로 분리한다. 신규/mutating 경로는 같은 Tx에서 request fence→검증 carrier→
   Account와 영향 scope 순서로 확보하고 현재 Guard/control 권한 뒤 semantic claim을 판정한다. 기존 삭제 제어 경로를 정상 접근과 구분한다.
   이미 차단됐다는 이유만으로 동일 key의 정상 삭제 replay까지 일괄 410 처리하지 않는다.
3. 멱등 mapping·동일 scope/generation request를 확인한다. replay면 owner/target/scope가 일치하는 기존 request의
   현재 상태를 반환한다. generation/count/checklist를 다시 만들지 않고 COMPLETED/FAILED도 기존 terminal을 보존한다.
4. 신규 접수는 현재 parent/child·Analysis/실행 상태를 lock 아래 재검증한다. 관계 생성/발행/purge가 같은 fence에
   참여해야 request-time count와 checklist를 고정할 수 있다. 단순 row count나 FK만으로 정합성이 보장되진 않는다.
5. Record 차단·generation/tombstone/request와 Analysis 차단/취소 의도를 동일 실제 Tx에 저장하고 commit 뒤 Result를 반환한다.
   Analysis 단계가 실패하면 전체 rollback이다. count가 0인 미구현 모듈 fixture를 production 완료 증거로 쓰지 않는다.
6. Worker가 별도 request/checkpoint/lease에서 재개한다. Compute 취소·DB/Object/key purge·실제 부재 검증은 접수 Tx 밖의 후속 작업이다.

새 접수의 초기 상태는 REQUESTED다. replay는 진행/terminal의 현재 상태일 수 있으므로 202를 새 작업 생성/물리 purge로
오인하지 않는다. FAILED는 일반 재접수로 ACTIVE 복구하지 않으며 operator remediation은 별도 lifecycle 계약이다.
다른 key의 같은 scope, 부모 삭제와 진행 중 child 삭제의 합류/uniqueness는 저장 명세에서 확정한다.
원본 scope의 접근 차단은 그 결정과 무관하게 유지한다. Root/DeletionRequest/멱등 저장 오류·UNKNOWN은 공통 기준을 따른다.

요청 timeout/브라우저 취소가 commit된 삭제를 되돌리거나 Worker를 취소하지 않는다. API는 외부 purge 종료를 기다리지 않는다.
장기 실행은 persisted checkpoint·각 정책 budget을 사용한다. 요청 ctx·브라우저 Cookie/JWT를 Worker 입력으로 보관하지 않는다.

### 수용 조건·미확정

- Record 성공 후 Analysis 실패/DB 오류이면 차단·generation·요청·count/checklist·mapping이 모두 rollback된다.
- 삭제 commit 후 새 Book/Import/Analysis 접수·발행이 차단된다. 앞선 생성/발행 commit이면 해당 데이터가 scope 계획에 포함된다.
- 동시/반복 같은 key는 같은 request, generation 1회 증가, 완료 item 재실행 없음. foreign/absent는 hidden 오류다.
- Account subtree만 대상으로 다른 Account/Member를 보존한다. 외부 purge 실패를 COMPLETED로 표현하지 않는다.
- 추적: TR-ACC-DELETE-007(계정 cascade), 011(중복), 012(정리 실패), 013(늦은 결과), TR-I14/15/19/24.
- 남은 결정: 최종 lock graph·count 고정·scope 중첩 처리·remediation·ID 준비 시점·Member 탈퇴 연계·public 410 누락.
