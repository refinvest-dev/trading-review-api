# CreateBook 착수 범위와 Core 차이 검토

검토일: 2026-11-16, 구현 갱신: 2026-11-17. **CreateBook Application·격리 PostgreSQL 저장 경로를 구현·검증했다.**
parent 시각 제약 제거와 source 차이는 [실제 검증](../../engineering/BOOK_CREATION_VERIFICATION.md)을 따른다. ADR-074/075 전체 채택·HTTP/운영 인계는 별도다. [CreateBook 카드](account-book-usecases/books.md)의
기존 의미를 첫 구현 단위로 좁혔으며 [CreateAccount 선례](../../engineering/ACCOUNT_CREATION_VERIFICATION.md)를 참고한다.

진행 범위는 **CreateBook Application + 작은 Tx-bound 저장 능력 + 격리 PostgreSQL 수용 테스트**다.
해당 Domain/Store/Use Case 범위를 구현했으며 API·migration·실제 권위 연결은 추가하지 않았다.

## 대조한 source

| 소유자 | 기준과 실제 확인 |
|---|---|
| Go | `9e013f3be8c000857b2af09792f5631e4b207440`(Go #82 병합). [Book 모델](https://github.com/refinvest-dev/trading-review-api/blob/9e013f3be8c000857b2af09792f5631e4b207440/internal/modules/tradingrecord/internal/domain/book/book.go)과 기존 Account 생성/조회·Runner·Snowflake. 실제 CreateBook 경로는 없음 |
| Core | `f7fe434a8d65d0d826d9750da0272cb04f8189a5`. [생성 서비스](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/book/create/CreateTradingBookService.kt), [Domain](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/TradingBook.kt), [저장](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JpaTradingBookStoreAdapter.kt) |
| Core 입력/출력 | [fingerprint](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt), [내부 Result](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/book/TradingBookResult.kt), [public Response](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/book/TradingBookResponse.kt) |
| Context | `33647a697dab68fe0636f5a8518061cada81f605`의 [public OpenAPI](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/openapi/core-api.yaml). 내부 Account/Book API·auth 후보와 공개 필드 보완은 관련 DRAFT와 구분 |

위 표는 착수 검토에서 고정한 source다. 이후 Go 업무/SQL 검증은 위 실제 검증 기록을 따르며 Kotlin runtime·HTTP/E2E는 실행하지 않았다.
정본/현재 Core 의미, 기존 Go 코드, 이번 권고안과 실제 실행 증거를 서로 구분한다.

## 유지할 생성·replay 의미

| 항목 | 첫 구현 기준 |
|---|---|
| 입력 | 검증 경로의 owner, path AccountID, body의 displayName/productFamily/positionMode/settlementAsset/reviewTimezone, 원 Idempotency-Key |
| 출처 | parent owner/venue·신규 ID/시각/status/generation/version은 client body를 신뢰해 결정하지 않음 |
| MVP | BINANCE parent, LINEAR_PERPETUAL + ONE_WAY + USDT, 기존 Go 이름/IANA 모델. wire catalog/Unicode 차이는 별도 연결 조건 |
| parent | 신규·replay 모두 현재 owner의 ACTIVE Account와 tombstone/관계 확인. ARCHIVED/deleting parent를 성공으로 재활성화하지 않음 |
| Book 초기 상태 | parent의 account/owner/venue 계승, ACTIVE/generation 0/version 0, latest Ledger 참조 없음. Import/Analysis/Compute 작업을 만들지 않음 |
| replay | 현재 parent/Book·소속 관계를 재검증. Core는 ACTIVE Book만 반환. 같은 key를 새로운 Book/실행으로 바꾸지 않음 |
| namespace | owner + **createTradingBook** + 원 key. parent별 namespace로 나누지 않음 |
| fingerprint | canonical AccountID decimal → displayName 원문 → productFamily → positionMode → settlementAsset → reviewTimezone 원문의 **6개 값**. 기존 UTF-8 byte-length/NUL/SHA-256 보존 |
| commit | Book와 완료 mapping은 동일 실제 Tx. 성공 Result는 commit 성공 뒤에만 반환. 실패하면 함께 rollback |
| 취소/UNKNOWN | 응답 유실은 생성 취소가 아님. 원 key로 경쟁을 해소하고 불명을 새 key/TTL/SELECT miss로 성공·실패 확정하지 않음 |

CreateAccount의 ARCHIVED Account replay를 Book replay에 그대로 적용하지 않는다. 같은 owner/key라도
parent/name/zone 등 fingerprint 입력이 달라지면 충돌하며, 현재 접근 거절과 충돌을 임의의 새 공개 오류로 합치지 않는다.

## 구현 전 확인할 차이와 권고

| 차이 | 권고와 경계 |
|---|---|
| Go에만 있는 `Book.createdAt >= parent.createdAt` | **격리 구현에서 제거·회귀 검증**. Core Domain에는 이 관계가 없고 현재 Go에는 New 경로에만 있다. parent 저장 정밀도/서버 시계 차이로 정상 요청이 실패할 수 있음 |
| Aggregate 자신의 시각 | 유효 범위와 updatedAt >= createdAt은 유지. parent 시각으로 child 시각을 max/clamp하거나 기존 시각을 다시 쓰지 않음 |
| replay mapping | Core 생성 서비스는 replay Book의 owner/ACTIVE를 읽지만 requested parent와의 명시 비교는 없음. Go는 NULL/0·owner/account/venue 불일치를 손상 mapping으로 구분하고 새 생성으로 복구하지 않음 |
| 이름/IANA | 기존 Go 모델 재사용과 공개 호환성 채택을 구분. Core UTF-16/ZoneId와 Go rune/고정 catalog의 차이를 실제 consumer 연결 전에 결정 |
| displayName | 내부 Result에는 보관하되 현재 Core public Response/OpenAPI의 Book에는 없음. 새 공개 필드 추가로 간주하지 않으며 P02 미채택을 우회하지 않음 |
| latest pointer | 신규 Domain 참조는 nil. 현재 공개 nullable/omitted 정책을 추측해 빈 문자열·가짜 ID로 채우지 않음 |
| 현재 Member/owner | 필수 주입 능력과 명시적 test stub을 구분. FK·숫자 OwnerID·과거 위임만으로 실제 권위를 증명하지 않음 |
| 잠금 순서 | Core의 현재 parent→claim 순서는 관측 사실. Go의 request namespace→parent→Book 후보는 별도 기술 설계/검증이며 전체 writer 적용을 증명하지 않음 |

시각 제약 제거는 부모 ACTIVE/owner/venue 검증 제거가 아니다. [기존 값 검토](account-book-storage/identity-and-values.md)에
기록된 precision/clock 반례를 닫는 좁은 변경이며 T05 전체 microsecond/wire 정책을 함께 채택하지 않는다.

## 구현 위치와 실행 흐름 제안

- `internal/application/book/create.go`: Command/Result 변환·권위·parent/claim/신규·replay·commit 이후 결과.
- `internal/adapter/outbound/postgres/book`: 필요한 parent/Book 로드·Insert·namespace/완료 mapping 능력.
- Port는 실제 소비자별로 작게 두고 기존 Account용 Store를 범용 CRUD/거대 UoW로 확장하지 않음.
- root `book.go` → `internal/composition/book.go`: Runner/같은 Scope·ID/clock/권위 능력 연결. 계층별 Module 객체는 만들지 않음.
- unit은 대상 옆, 교차 계층 검증은 `tests/integration/bookcreate`. 실제 소비자가 없는 파일/package는 만들지 않음.

입력/권위와 승인된 metadata·ID 준비는 business Tx 밖에서 처리한다. 정상 replay의 불필요한 ID 발급을 피하는
선행 조회가 있어도 miss를 최종 생성 허용으로 사용하지 않는다. 최종 Tx는 namespace 직렬화 후 parent를 잠그고
현재 Guard를 재확인한 뒤 의미 비교·신규 Insert/완료 mapping 또는 기존 Book replay를 결정한다.
fence 확보와 semantic claim을 구분하며 guard 실패의 잠정 쓰기는 모두 rollback한다. Compute/Storage I/O는 없다.

Account row lock을 사용하는 격리 검증과 root-independent carrier/전체 writer graph의 production 채택을 구분한다.
별도 control/lease/Workflow table이나 migration을 첫 생성 예제로 임의 도입하지 않는다.

## 필수 수용 기준

| 대상 | 기대 결과 |
|---|---|
| 생성 | 부모 ID/owner/venue 계승·초기 상태/pointer·저장 metadata 일치. 부모 변경/다른 작업 생성 없음 |
| parent | foreign/absent, tombstone/purge, ARCHIVED/deleting parent 거절. rejected 요청이 Book/미완료 claim을 남기지 않음 |
| replay | 원 identity·현재 ACTIVE parent/Book, 정확한 관계와 fingerprint. NULL/0/foreign/없는 target을 새 생성으로 복구하지 않음 |
| 동일 key 경합 | 같은 입력 → Book/완료 mapping 각 1개. 다른 parent/name/zone → 현재 권한 확인과 명시 충돌. 실제 blocker 관측 |
| 삭제 경합 | 삭제가 parent lock을 먼저 얻으면 생성 차단. 생성이 먼저 commit되면 후속 삭제 inventory에 포함되는 순서 검증. 전체 writer 수용과 구분 |
| rollback | claim/Insert/완료 전후 오류·취소·panic·완료 0건·DB FK/unique/commit 실패에서 Book/mapping 전체 rollback |
| Tx/ID | missing/closed/foreign/nested 거절, fallback 없음. durable Snowflake는 business Tx 밖, replay에 재발급/재사용 없음 |
| 시각 | parent가 child metadata보다 늦어도 자기 시각 불변식이 유효하면 생성. zero/범위 밖/updatedAt 역전은 계속 거절 |
| 값/결과 | 이름·zone 원문/6개 fingerprint 순서·bigint decimal 보존, RETURNING/재조회와 첫 응답/replay 시각 일치 |
| UNKNOWN | 성공 Result 억제와 원 원인 보존. 실제 commit 응답 유실/복구를 실행하지 않았다면 별도 미수용으로 기록 |

### Source-derived fingerprint 예

입력은 AccountID=`9007199254740993`, name=`한글 book`, family=`LINEAR_PERPETUAL`, mode=`ONE_WAY`,
settlement=`USDT`, zone=`Asia/Seoul`이다. Core helper와 위 입력 순서를 독립적으로 계산한 값은
`e28915c2d7f4e675f0f24e13607f3c219ad4fa6be58aa1485643bbde9c4e1308`다.
이 값은 Context canonical vector 채택이나 Kotlin runtime 실행 증거가 아니다. 구현에서는 원문/UTF-8 길이와
다른 parent/name/zone의 구분을 독립 기대값·실제 SQL 경합으로 확인한다.

## 완료 경계

착수 검토 뒤 **격리 구현과 parent 시각 제약 제거를 진행·검증**했다. 실행/미실행 범위는 위 실제 검증 기록을 따른다.
필요한 ADR-074/075 범위·Core 서비스/위임·실제 Member 권위·오류·값/DTO를 정한 뒤 HTTP를 연결한다.
기존 DB history/FK/ID/node registry/restore·전체 writer graph·Core TR writer 중단 증거는 운영 인계 전에 확인한다.
재처리 receipt/retention·입력 profile의 정책을 CreateBook에 자동 확대하지 않는다.
