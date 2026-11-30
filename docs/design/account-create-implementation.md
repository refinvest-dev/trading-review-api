# CreateAccount 첫 구현 범위와 착수 조건

후속 ADR-089의 권한 적용과 검증은 [회원 권한 잠금](../../engineering/ACCOUNT_CREATION_AUTHORITY_VERIFICATION.md)과 [전용 Go POST 검증](../../engineering/ACCOUNT_CREATION_HTTP_VERIFICATION.md)을 따른다.

검토일: 2026-11-16. **기존 동작 대조와 첫 격리 구현 범위**다. 아래 Application·PostgreSQL 저장 경로를
명시 범위로 구현·검증했다. [실제 검증 기록](../../engineering/ACCOUNT_CREATION_VERIFICATION.md)과 미실행 범위를 함께 읽는다.
제품 정책 전체 채택·HTTP/운영 인계를 선언하지 않는다.
[CreateAccount 카드](account-book-usecases/accounts.md), [저장/Tx](account-book-storage/transactions.md),
[준비도](../../engineering/DESIGN_READINESS.md)를 첫 구현 하나의 읽기 단위로 연결한다.
Book 생성·삭제·Import·Analysis·재처리 구현은 이번 단위에 포함하지 않는다.

## 대조한 기준

| 구분 | 고정 source와 확인 범위 |
|---|---|
| Go | `60bad39543511fd2e3827c70c699de8b2d208c9a`: 기존 Account Domain·ownerquery·Runner·Snowflake와 receipt SQL 실험 병합 기준. 실제 Account 생성 경로는 없음 |
| Core | [CreateTradingAccountService](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/account/create/CreateTradingAccountService.kt), [요청 검사](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt), [생성 테스트](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/test/kotlin/com/refinvest/core/tradingreview/application/account/CreateTradingAccountServiceTest.kt): 기존 생성/replay 의미와 vector |
| Core 저장 | [멱등 adapter](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingIdempotencyStoreAdapter.kt), [Account adapter](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JpaTradingAccountStoreAdapter.kt), [Account entity](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingAccountJpaEntity.kt): 같은 Tx 내 저장/매핑과 Long ID. 실제 대상 DB catalog 증거와 구분 |
| Context | [현재 public 계약](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/openapi/core-api.yaml)과 [ADR-075 연결 초안](https://github.com/refinvest-dev/context/blob/33647a697dab68fe0636f5a8518061cada81f605/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md). 후자의 내부 API·인증·응답 보완은 DRAFT이며 채택하지 않음 |

Core 파일은 source를 읽어 대조했다. 이번 작업에서 Kotlin 테스트·기존 HTTP·DB 경로를 실행하지 않았다.
아래 테스트 표는 수용 기준이며 실제 수행/미실행 결과는 [검증 기록](../../engineering/ACCOUNT_CREATION_VERIFICATION.md)을 따른다.

## 유지할 기존 의미

| 항목 | 첫 구현 기준 |
|---|---|
| 입력/결과 | 검증 경로가 제공한 owner, venue, displayName, Idempotency-Key → Account ID/venue/displayName/status/createdAt. HTTP DTO와 Domain Snapshot은 별개 |
| 생성 | 새로운 ACTIVE Account, generation/version 0. Book·Worker job·Compute 호출은 만들지 않음 |
| 성공 | 현재 public `POST /trading-accounts`는 동기 201. Application Result는 실제 commit 성공 뒤에만 반환 |
| namespace | owner + **`createTradingAccount`** + 원 key. 내부 route나 새 Go 함수명으로 operation을 바꾸지 않음 |
| key | Core의 `[A-Za-z0-9._~-]+`, 길이 1~128. trim·대소문자 변환·새 키 발급 없음 |
| fingerprint | `venue.name`, `displayName` 순서. 각 값의 UTF-8 바이트 길이를 ASCII 십진수로 쓰고 NUL 1바이트 뒤 원 바이트를 이어 SHA-256, lowercase hex. key/owner/ID/trace/JSON 문법은 payload hash에 넣지 않음 |
| replay | 같은 key/의미면 같은 Account identity와 현재 허용된 metadata. ACTIVE/ARCHIVED 반환, 삭제 상태 거절. 원 응답 bytes·과거 허용 상태를 무조건 복제하지 않음 |
| 충돌 | 같은 namespace에서 다른 fingerprint는 conflict. 다른 owner/operation은 독립. 같은 이름/다른 key를 같은 Account로 합치지 않음 |
| 취소/불명 | commit 전 취소는 rollback 정리, 응답 유실은 생성 취소가 아님. commit UNKNOWN이면 같은 key로 권위 DB의 이전 경쟁을 해소하며 새 key로 재접수하지 않음 |

Core의 고정 vector는 venue=`BINANCE`, displayName=`한글 account`에서
`f38b3f15a266ba192070f5f5bfe13fbace3bc8bb56f5ce213209ff293a174f72`다.
공백·NFC/NFD·구분자 충돌 반례도 원문 그대로 비교한다. 재처리 logical hash/receipt codec으로 바꾸지 않는다.

## 권고하는 구현 단위

**1차 격리 구현**은 기존 Domain 위 Application + 작은 Tx-bound 저장 능력 + 격리 PostgreSQL 테스트다. 해당 범위를 구현했으며 정확 source/검증은 위 기록을 따른다.
API에 mount하거나 기존 DB를 변경하지 않는다. production에 사용 가능한 인증/권한 구현이 없을 때
owner 숫자·항상 허용하는 fake를 production 경로로 연결하지 않는다.

| 소유 위치 | 실제 소비자가 생길 때 추가할 내용 |
|---|---|
| `tradingrecord/internal/application/account/create.go` | Execute(ctx, Command) (Result, error), 입력 검사·fingerprint·생성/replay 분기·commit 이후 Result |
| `tradingrecord/internal/port/outbound` | 해당 Command에 필요한 Tx 함수/능력만. 생성 Insert·owner로 제한한 replay용 Load·claim/complete. 거대 Repository나 모든 Use Case 공통 interface 없음 |
| `tradingrecord/internal/adapter/outbound/postgres/account` | 새 Account Insert, 정확한 namespace claim/complete, replay용 현재 상태/Guard 읽기. 기술 Scope binding은 adapter/조립만 알며 Application에 pgx/Pool을 넘기지 않음 |
| module 조립 | 실제 소비자에 필요한 최소 facade/binder만 추가. bootstrap이 중첩 internal을 import하거나 아직 없는 HTTP endpoint를 선제 공개하지 않음 |
| 테스트 fixture | integration 전용 DB의 고유 schema에서 검증할 최소 relation. 테스트 DDL은 설치/upgrade migration이나 실제 Core table 인계의 대체물이 아님 |

파일명·작은 interface 개수는 구현에서 실제 소비와 import cycle을 보고 정한다. 이름만 맞춘 빈 package와
범용 CQRS bus/BaseUseCase/BaseRepository는 만들지 않는다. command의 aggregate Load는 Store 책임이다.
순수 owner query Reader를 write 권한·현재 Guard의 대체물로 사용하지 않는다.

## Application과 하나의 실제 Tx

1. 요청 형식과 신뢰할 수 있는 호출 경계를 구분한다. Command의 OwnerID 자체는 인증 증명이 아니다.
   실제 서비스/위임·현재 Member 권위는 Core/Go 계약과 별도 연결이며 remote 호출은 business Tx 밖이다.
2. metadata/ID 발급은 [기존 설계](account-book-storage/identity-and-values.md)를 따른다.
   durable Snowflake는 business Tx 밖의 별도 발급 단위다. race로 쓰지 않은 ID는 재사용하지 않는다.
   가능한 committed replay는 먼저 확인할 수 있으나 그 조회만으로 최종 write/replay 판정을 끝내지 않는다.
3. 실제 Runner callback에서 동일 Scope에 저장 능력을 binding한다. namespace 직렬화 뒤 필요한
   현재 owner/Account/Guard를 확인하고 semantic claim을 판정한다. 잠금 순서는 다른 writer와 함께 검증한다.
4. 신규라면 `Account.New` → Insert → 같은 claim의 resource mapping complete를 **같은 실제 Tx**에서 수행한다.
   replay라면 owner-filtered로 현재 resource/차단 상태를 읽고, 신규 Insert/complete/ID 재사용을 하지 않는다.
5. callback 오류·취소·panic·mapping 완료 실패는 resource와 claim 모두 rollback한다.
   성공 후보를 callback 안에서 HTTP/외부 이벤트로 발행하지 않는다. 종료된 Scope·Aggregate는 재사용하지 않는다.
6. Runner commit 성공 뒤 Result를 반환한다. UNKNOWN은 DB 미확인 상태로 보존하고 기존 Runner의
   오류 분류/정리를 사용한다. 새 connection의 SELECT miss만으로 이전 rollback을 확정하지 않는다.

직렬화 수단은 실제 unique 제약/잠금과 READ COMMITTED 후속 조회로 검증한다. 멱등 key/fingerprint만
독립 Tx로 먼저 commit해 미완료 예약을 남기지 않는다. receipt SQL 실험의 advisory/marker/retention table을
복사해 Account 생성용 production schema로 확정하지 않는다.

## source 차이와 구현 전 판정

| 항목 | 관측/우려 | 이번 처리와 다음 확정 위치 |
|---|---|---|
| nullable replay mapping | Core `getLong(resource_id)`는 SQL NULL을 0과 구분하지 않음 | Go는 NULL·잘못된 target·다른 owner 매핑을 정상 replay/새 생성으로 해석하지 않음. 손상 mapping은 별도 정합성 오류/복구 대상으로 테스트. 공개 safe code/status는 Context에서 정함 |
| replay와 삭제 | Core 생성 replay의 find는 잠금 없는 현재 조회 | Go의 실제 replay/삭제 잠금·tombstone 경합을 검증해야 함. 일부 SELECT만으로 모든 writer의 삭제 우선권을 증명하지 않음 |
| 이름 | Go Domain은 유효 UTF-8·NUL 없음·rune 1~100. Core는 Kotlin UTF-16 길이/DTO 검증 | 정상 공통 입력과 차이 vector를 구분. emoji 51~100·NUL·손상 Unicode의 public 허용 차이는 Context T05/consumer 결정 전 조용히 변경하지 않음 |
| metadata | Core 생성은 `clock.instant()`를 Domain/Result로 전달하고 insert 후 재조회하지 않음. Go Domain의 `Round(0)`은 monotonic 제거이며 microsecond 반올림이 아님 | 기존 T05의 microsecond pin은 권고안. 신규 생성/DB 재조회/replay 시각 일치·carry/표현 범위를 실제 SQL로 검증하고 정책 확정. 기존 저장 시각을 일괄 반올림하지 않음 |
| Member 권위 race | Member 존재 FK·서명된 과거 위임만으로 현재 허용을 보장할 수 없음 | 실제 authority 읽기와 commit 선형화는 별도 계약/수용 조건. test fake 성공을 운영 권위 검증으로 보고하지 않음 |
| ID | 현재 Core Account entity는 Long, Go는 positive typed ID/Snowflake | 기존 UUID를 무조건 변환한다는 전제 제거. 실제 대상 DB/ID history·node registry·발급기 누락/restore는 인계 전 검증 |
| wire | public 생성 응답 선언에 Core 삭제 replay의 410이 빠져 있음 | 내부 create scope/audience·410·손상/UNKNOWN 오류는 ADR-075 등 Context에서 확정한 뒤 mount. 재처리 endpoint profile/1MiB·180일 정책을 확대하지 않음 |

손상/기술 오류를 사용자 invalid input이나 RESOURCE_DELETED로 무조건 숨기지 않는다.
`errors.Is/As`로 내부 원인을 구분하고 공개 메시지·HTTP 상태는 adapter/정본 registry에서 해석한다.

## 필수 수용 기준

| 범위 | 확인할 결과 |
|---|---|
| Application | 신규 ACTIVE/0/0·owner/venue/원문 보존, Book/job 없음, commit 오류 시 성공 Result 없음 |
| 동일 key | 두 실제 connection의 동시 동일 입력 → Account/완료 mapping 각 1개. 서로 다른 입력 → 한 생성과 한 conflict |
| 분리 | owner/operation namespace 격리, 같은 displayName/다른 key → 별도 identity |
| replay | ACTIVE/ARCHIVED 현재 metadata, 삭제 Guard 거절, owner 불일치/NULL mapping/없어진 target을 새 생성으로 복구하지 않음 |
| 원자성 | Insert 뒤·complete 전/후 오류·취소·panic 시 claim과 Account 전체 rollback. 재접수 가능한 key와 신규 ID 안전성 |
| Tx 수명 | missing/closed/foreign Scope·nested Tx 거절, Pool fallback 없음. callback 뒤 capability 사용 차단 |
| 호환 vector | Core fingerprint 고정값·길이 접두/UTF-8/NFC 차이, 이름/시각 공통/차이 경계 분리 |
| SQL/관측 | unique/FK/required CHECK의 실제 SQLSTATE, blocker를 확인한 경합. timeout을 경합 성공 증거로 사용하지 않음 |
| UNKNOWN | 기존 Runner UNKNOWN 전파와 성공 Result 억제; 실제 commit 응답 유실·원 key fencing 복구가 없으면 전체 복구 수용 미완료로 기록 |

## 착수와 완료 경계

| 단계 | 필요한 결정/증거 | 닫는 범위 |
|---|---|---|
| 이번 문서 | source·정본 차이, 링크/anchor·변경 범위 검토 | 첫 기능의 구체 범위와 미결 조건 정리 |
| 격리 구현 | **기존 생성/replay 의미 유지 + Application/격리 DB 저장 경로**의 명시 범위로 구현·검증. current Guard 우선·RETURNING metadata·값/권위 차이는 검증 기록에 구분 | 신규 16 root group·43 subcase 검증. 실제 HTTP/DB 인계 활성화 아님 |
| HTTP 연결 | ADR-074/075의 필요한 create/read replay 부분·정확 auth/delegation/authority·오류·값/wire·실제 Core consumer 합의 | 정상 인증/현재 권한을 통과한 실제 Core→Go 생성/replay 경로 |
| 기존 DB 인계 | migration/history/FK/legacy ID·node authority/restore·모든 관련 writer graph·Core TR writer 중단 증거 | 같은 업무 데이터를 Go만 쓰는 실제 전환 |

설계 제안·격리 테스트 성공·실제 HTTP 수용·운영 인계를 각각 기록한다. 나머지 모든 Account/Book 정책이나
재처리/Workflow의 전체 gate를 첫 생성 Application 착수의 선행 과제로 묶지 않는다.
