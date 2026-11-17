# Account·Book 잔여 결정 리뷰

상태: **검토 권장안 선택·미채택 항목과 운영 증적 대기 정리**. 새 업무 코드를 구현하지 않는다.
기준 Go `07118fa24cac356c523620faa5fa775d896e358a`, Core `dc206eeadefbd701d2d9cc856081d6ce858a0c51`, context 제품 리뷰 초안 `4da3c56dbe5ae28599b7c88065d909955dd40032`.
[제품 P01~P04 권장안](https://github.com/refinvest-dev/context/blob/4da3c56dbe5ae28599b7c88065d909955dd40032/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md)이 제품/wire 검토의 소유 문서다.

## 이 문서에서 결정하는 것

설계 문서를 더 나열하는 대신 각 항목의 우선안을 선택하고 채택 조건/증적·후속 범위를 구분한다.
기존 확정은 유지한다. **새 권장안 선택은 정책 채택·운영 검증·코드 구현 승인이 아니다.**
문서 PR merge와 기능 범위 확정도 구분한다. 다음을 상태값으로 사용한다.

| 상태 | 의미 |
|---|---|
| 기존 확정 | 사용자 결정·채택 ADR/작성 규약을 유지. 새 승인 요청 대상이 아님 |
| 우선 권장 | 대안을 비교해 이번 리뷰의 우선안을 정함. 제품 계약/기술 검증·적용은 남음 |
| 증적 대기 | 환경/기존 데이터/성능·복구 증거 없이는 선택을 확정할 수 없음 |
| 범위 밖 | 실제 소비자·필요가 없어 지금 도입하지 않음 |

기존 확정은 독립 Go API/Worker·동일 PostgreSQL의 Trading Review만 인계·Core legacy 쓰기 중단,
초기 Core HTTP 중계/향후 Gateway·Python Compute 계산·Module First/nested internal·Tx-bound 방향,
Root Snowflake 선택·기존 UUID 보존·Reader/Store·C/Q/Result와 API req/res 책임 분리다.
모든 Use Case interface/공통 BaseAggregate/Repository/Service는 강제하지 않는다.

## 우선순위와 선택표

P는 context 초안의 제품 리뷰 ID, T/E는 이 문서의 로컬 기술/운영 검토 ID다. 정본 Scenario ID나 채택 ADR이 아니다.

| 순서·항목 | 우선안 | 상태 | 완료에 필요한 것 |
|---|---|---|---|
| P01 archive | [ADR-083 채택 정책](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)으로 Book metadata Get/List만 채택; 생성/replay ACTIVE 요구·삭제/grant 유지 | 좁은 채택·나머지 후보 | metadata 실제 구현/수용·Core/Go/consumer 정합화, replay/삭제 등 P01 나머지는 별도 결정 |
| P02 Book 응답 | displayName optional additive 제안, pointer는 known-none null/unknown 생략 | 우선 권장 | schema/consumer·저장 projection·nullable 검증 |
| P03 오류/trace | 기존 envelope/code·안전 message catalog·중계 인증 분리·correlation | 우선 권장 | operation별 error/공개 문구·internal→public mapping/trace 증거 |
| P04 내부 인증/status | 별도 통합 profile 후보, read/create/delete 구분·기존 삭제 status의 내부 GET | 우선 권장 | issuer/authority·키 운영·scope/route schema·Member lifecycle |
| T01 Guard/lock | public request fence→공유 Account control carrier→Account→Book, Guard 뒤 semantic claim·read-only replay 별도 | 우선 권장 | 전체 writer conflict graph·같은 Tx·실제 SQL 경합/성능 |
| T02 삭제 control | parent provenance와 Root-independent 공유 carrier 우선안, mutation/read 분리 | 우선 권장 | 저장 위치/retention/legacy 누락·Root 소멸 후 fence·lease 검증 |
| T03 scope overlap | 기존 child request/checkpoint 보존·상위 차단 유지, 공통 purge는 멱등 | 우선 권장 | 요청시점 count/계획·scope 세대·original/remediation 상태/완료 증거 정의 |
| T04 ID 발급 | 현 durable allocator를 첫 구현 후보로 유지하고 Tx 밖 발급·최종 claim, prefetch/block은 보류 | 우선 권장+증적 대기 | missing-row 초기화/권위 registry·seed/backup/장애·실제 SLO 검증 |
| T05 metadata/값 | Core helper와 같은 microsecond 반올림 후 pin, 이름 원문/rune·고정 IANA catalog | 우선 권장 | 로컬 비교 기록 완료, DB/최초 strict ingress·실제 legacy/Compute 규칙 검증 대기 |
| E01 migration | 기존 history read-only 보존을 원칙으로 authority/baseline 선택 | 로컬 관측 완료·대상 증적 대기 | 확정 target/history·authority/최소 권한/복구·설치/upgrade 리허설 |
| E02 실행 인계 | Core 중단→기존 작업 분류→리허설→Go 검증→인증 Core 중계 | 기존 방향·운영 증적 대기 | 모든 TR writer 배제·실제 Run/ACK/TTL/control·key/object·복구 범위 |
| 범위 밖 | 새 Archive/Rename/PATCH·generic UoW/CRUD·다중 DB·gRPC 병행 | 범위 밖 | 별도 실제 요구가 생길 때 검토 |

## T01: 보수적 fence를 출발점으로 삼음

대안은 모든 query/write의 배타 잠금, 초기 scope fence, shared parent/exclusive Book 최적화다.
**권장안은 초기 scope fence**다. 일반 Get/List는 기존 단일 statement snapshot 원칙을 유지하고 FOR UPDATE를
넣지 않는다. 새 public write는 [Import 통합 IT-T01](importing-decisions.md#it-t01--공통-잠금-우선안-정합화)의
request fence→공유 carrier→Account→Book→필요 하위 scope 순서를 따른다. semantic claim 판정은 현재 Guard 뒤다.
기존 scope 뒤 새 key claim 제안은 이 공통 우선안으로 대체하며 아직 실제 SQL/경합을 검증한 규칙은 아니다.
서로 다른 Book도 같은 Account에서 직렬화되는 비용은 측정 대상으로 둔다. 정합성 증거 없이 lock mode를 최적화하지 않는다.

읽기 전용 replay는 committed mapping/current 허용 결과의 조회다. 새 claim·상태 변경이 없으므로 일반 write의
쓰기 잠금 규칙으로 Root 존재를 강제하지 않는다. miss는 미접수 증거가 아니며 새 write Tx에서 최종 uniqueness/
Guard를 확인한다. 이 예외를 mutating control·새 admission의 Guard 우회로 확대하지 않는다.
Record/Analysis는 같은 실제 Tx에 binding한다. callback 결과는 commit 전 성공으로 노출하지 않고,
UNKNOWN은 같은 key/fence로 복구한다. scope 수명/rollback은 기존 ADR-0001을 재정의하지 않는다.

## T02: 필요한 control provenance부터 보존

대안은 살아 있는 Root만 조회, 기존 request/plan의 불변 provenance 확장, 별도 전역 Guard table 도입이다.
**권장안은 필요한 request/plan provenance부터 확장하는 설계**다. 아직 물리 column/table/DDL을 채택하지 않는다.
V13 session task의 account_id는 Session 0개인 Book의 보편적인 parent registry가 아니며 client 값으로 보완하지 않는다.
필요한 값은 검증된 owner/target·parent identity, scope/generation·원본 request/plan 연결 등이다. token/원문 거래값은 넣지 않는다.

provenance를 보관하는 것과 그 row가 concurrency fence가 되는 것은 다르다. Root가 purge된 뒤 parent/child purge·
중첩 request·Worker의 공통 lock anchor가 남는지 conflict graph로 검증한다. request/plan만으로 증명되지 않으면
그때 수명이 맞는 작은 Guard anchor 대안을 검토한다. 모든 scope에 새 table을 일괄 생성하지 않는다.
기존 누락 provenance의 backfill·읽기 status/replay·상태 변경 가능한 control을 각각 구분해 검토한다.

## T03: scope overlap과 count 의미

권장안은 원본 child request의 identity/count/checkpoint/terminal 이력을 그대로 두고 상위 차단을 우선하는 것이다.
상위 요청의 새 request-time count는 그 시점의 live logical 집합을 같은 fence 아래 고정하는 방향을 제안한다.
과거에 이미 purge된 child를 live count에 다시 더하거나, 기존 child count를 상위 count에 단순 합산하지 않는다.
cleanup에 남은 external/control resource는 logical count와 별도로 plan에 포함할 수 있어야 한다.

이는 **구체화할 권장안**이며 정확한 집합/retention·요청 간 완료 evidence 공유 규칙은 context lifecycle과 함께 결정한다.
child를 자동 COMPLETED로 바꾸지 않고 각 request의 요구 component에 대한 실제 부재를 검증한다.
같은 물리 purge의 재시도는 안전하게 멱등 처리하되 lease/attempt와 completion CAS가 필요하다.
V14의 original/remediation partial unique와 FAILED terminal·새 remediation identity를 보존한다.
parent generation과 child generation을 같은 정수 값으로 덮거나 Raw-only를 Book 전체 무효화로 해석하지 않는다.

## T04: Snowflake 선택과 발급 구현을 분리

Snowflake는 기존 확정이다. 발급 구현 대안은 process-memory+node lease, 현 per-ID DB durable state,
block/window reservation이다. **첫 후보는 기존 durable 구현 유지**다. 재시작/같은 authority node 경쟁을 검증한
코드를 활용할 수 있고 아직 측정되지 않은 성능 필요로 새 background coordinator를 추가할 이유가 없다.

DB 왕복·ID node hotspot/DB 장애 의존 비용이 있으므로 운영 채택/SLO 승인은 보류한다. 인증/입력 뒤 필요하면
committed replay를 읽고, business Tx 밖에서 후보 ID/시각 준비 후 최종 Guard/claim을 한다. gap은 정상이며 재사용하지 않는다.
node registry·Core local generator·legacy high-water·primary/backup/restore 범위가 확인돼야 실제 생성 경로에 연결한다.
숫자가 같아도 table이 다르니 안전하다는 가정이나 UUID fallback은 두지 않는다. 목표 부하에서 비용이 불충분하면
epoch/bit/legacy identity 의미를 보존한 reservation 대안을 별도 ADR/실험으로 비교한다.

## T05: metadata·이름·timezone의 경계

metadata는 Core의 +500ns 후 microsecond 처리와 맞춰 Application에서 반올림/pin하는 안을 권장한다.
0.499/0.500·second/day carry·표현 범위/DB round-trip과 최초/replay precision을 검증한다. 기존 createdAt 재작성이나
원본 거래/hash/deadline의 일괄 반올림은 하지 않는다. Go Domain의 parent createdAt 추가 비교는 제거 검토 후보다.

이름은 원문·공백/Unicode 보존, Go rune 1~100 기준을 권장하며 Kotlin UTF-16 경계 차이를 기록한다.
IANA는 고정 catalog로 validation을 재현하되 JDK/Compute/legacy 이름·alias를 실제 비교한다.
catalog 이름 검증을 timezone 계산 rule/version 검증으로 확대하지 않는다. 미지원 저장값을 default로 치환하지 않는다.

## E01/E02: 지금 확정할 수 없는 운영 선택

현재 자료만으로 실제 DB baseline/migration 도구·node seed·키 운영 수치·lease/deadline을 선택하지 않는다.
그 대신 [인계 계획](account-book-storage/handover.md)의 실제 history/catalog/기존 작업/권한·backup/복구 증거가
필요한 항목으로 분리한다. filename 장부·격리 fixture·문서 CI는 사용자 데이터 DB의 상태를 증명하지 않는다.
최초 결정 리뷰는 DB 미접속이었다. 후속 E01/E02에서 로컬 Core 후보/integration을 읽기 전용으로 조사했다.
실제 배포 대상 확인·authority 채택·DDL/migration/seed·purge·secret 변경은 수행하지 않았다.

Core PR #124와 Go PR #25는 merge됐고, 이번 초안 수정 전 Core 문서 동기화는 32개 파일 PASS였다.
이번 context 초안 변경은 다시 Core snapshot 전파 대상이며 전파 완료를 미리 주장하지 않는다.
Core legacy Trading Review를 껐다는 운영 증거는 문서 snapshot 동기화와 별개다.

## 적용 순서와 다음 작업

| 단계 | 산출물·진행 조건 |
|---|---|
| 이번 리뷰 | P01~P04/T01~T05/E01~E02의 구체 우선안·대안·증적/채택 상태. 문서만 변경 |
| 제품 계약 리뷰 | P01 archive/replay/삭제, P02 Book field/NULL, P03 오류·P04 auth/status를 context에서 정본·ADR와 대조해 채택 범위 기록 |
| schema 초안 | 그 리뷰 범위로 OpenAPI draft·positive/negative examples·오류/headers·scope/status control query를 구체화. runtime 비활성 유지 |
| 저장/환경 검증 준비 | lock/overlap/provenance·ID/precision·history audit의 필요한 증거를 좁혀 검증 계획 확정 |
| 구현 전환 | 확정할 업무 범위·계약/gate·수용 기준과 명시적인 구현 전환이 있어야 시작 |

새 문서를 만들었다는 이유로 같은 결정을 다시 "미정"으로 되돌리지 않는다. 선택된 권장안과 남은 증거를
이 ID로 갱신한다. 일반 "다음 작업"은 현재 설계/계약 검토 작업의 계속이며 새 Store/HTTP 작성 승인이 아니다.
Account/Book 첫 구현 범위가 정해져도 Import/Normalization/Analysis·삭제 전체가 설계/구현 완료된 것은 아니다.

## 최초 잔여 결정 리뷰의 검증 범위

최초 실행은 기존 정본/source·문서 대조와 Markdown 링크/fence/공백/변경 범위·기존 OpenAPI 보존 검사다.
새 권장안에 대한 API/SQL/경합/Member authority/ID 부하·DB audit/E2E는 **미실행**이다.
기존 CI 성공은 권장안의 동작/보안·성능/운영 채택 증거가 아니다.

참조: [Domain](account-book-domain.md), [Use Cases](account-book-usecases/README.md),
[API mapping](account-book-api-mapping.md), [저장](account-book-storage/README.md),
[Tx/삭제 control](account-book-storage/transactions.md), [Root 이후 control·overlap](account-book-storage/control-and-overlap.md), [현재 구현](../../engineering/IMPLEMENTATION_STATUS.md).

## T01~T03 후속: source로 좁힌 우선안

기존 T02/T03의 control·count 방향과 미채택 상태를 유지한다. T01의 request fence 상대 순서는 위 통합 우선안으로 정합화했다. Session task만으로 Session 0개 Book의 부모를
항상 찾을 수 없고, Root 이후 control이 남으므로 provenance만으로 공통 mutex까지 해결되지는 않는다.
[후속 설계](account-book-storage/control-and-overlap.md#t02-공통-control-anchor-우선안)는 호환되는 기존 control carrier
재사용을 먼저 검토하고, 부족하면 최소 Account 공유 carrier를 분리하는 **row 우선안**이다. transaction advisory lock은
key/전체 참여·부하를 검증할 대안이며 물리 table/DDL·runtime API는 아직 선택/생성하지 않았다.
carrier는 scope row 앞에, public key가 필요한 경로의 namespace fence는 carrier 앞에 둔다.
Go 기존 실험은 새 carrier·전체 공통 순서를 검증하지 않았다.

parent live count는 과거 child count와 합산하지 않고 Root가 사라져도 잔여 정리 범위를 보존한다.
parent는 기존 child/검증된 remediation coverage를 의존하며 양쪽 완료 대기 순환·FAILED 원본 덮어쓰기를 만들지 않는다.
[T01 writer graph](account-book-storage/transactions.md#t01-후속-source-대조와-writer-graph)와 18개 기술 계획·
Context의 10개 제품 계획으로 검증 범위를 좁혔다. T04/T05는 아래 로컬 비교/후속 검토로 연결했고, 다음은 E01/E02 실제 환경 증거다. 일반 다음 요청이 업무 구현 승인은 아니다.

## T04/T05 후속 source·값 비교

[상세](account-book-storage/identity-and-values.md)와 [측정 기록](../../engineering/ACCOUNT_BOOK_MODEL_VERIFICATION.md#t04t05-값-표현의-로컬-비교-증거)에 발급 권위·missing node 자동 초기화와 seed/restore gate를 구분했다.
현 per-ID 후보 유지와 Snowflake 확정을 구분하며 신규 namespace 초기화와 운영 중 missing/reset state의 fail-closed는 추가 설계/검증 대상이다.

로컬 이름 13개·timestamp 8개·Go JSON 8개 비교, JDK/Go/로컬 Compute catalog 차이를 기록했다.
JSON decode가 손상 Unicode를 U+FFFD로 바꾸면 Domain 검증만으로 원문 손상을 검출할 수 없어 최초 Core parse와 내부 Go parse를 함께 검토한다.
이름 scalar/rune·microsecond metadata·parent 비교 제거는 우선 권장안이며 제품 정책 채택이나 코드 수정이 아니다.
제품 8개·기술 12개 계획과 실제 DB/HTTP·legacy/Compute 규칙·SLO는 미실행이다. 다음은 E01/E02 read-only 조사와 운영 인계 증거다.

## E01/E02 로컬 조사와 남은 결정

[환경 구분](account-book-storage/environment-handover.md)과 [관측 기록](../../engineering/ENVIRONMENT_HANDOVER_REVIEW.md)에
Core 후보 TR table 부재, integration filename 장부/삭제 지원 table 부재·Compute 소유권과 ACK 실패를 기록했다.
이제 read-only 조사가 전부 미실행인 상태는 아니다. 실제 target DB/schema·설치/upgrade·authority/baseline·
최소 권한·backup/복구와 모든 Core TR writer 배제는 여전히 증거가 필요하다. 새 10개 기술 수용 계획은 미실행이다.
다음은 대상 확인 및 수용 정책/잔여 계약 리뷰다. DB 대상 지정만으로 새 Store/Use Case/API 구현이나 migration 실행을 승인하지 않는다.
