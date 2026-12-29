# 기존 PostgreSQL 인계와 검증 계획

상태: 운영 적용 전 계획. 최초 작성은 DB 미접속이었고, 후속 로컬 읽기 전용 조사는
[현재 E01/E02 기록](ENVIRONMENT_HANDOVER_REVIEW.md)에 구분했다. DDL·purge는 실행하지 않았다.
[source inventory](CORE_PERSISTENCE_INVENTORY.md)와 JSON manifest는 코드 조사 결과다.

Import pin에 한정한 최신 [로컬 사전 집계/SQL](import-pin-readiness/README.md)과 [행별 legacy inventory 절차](../docs/design/import-pin-legacy-inventory.md)를 추가했다. target/history·baseline/설치 승인은 그대로 미확정이다.

Go migration·Auth 권한 SQL·설정의 순서와 되돌리기, 시험용 DB 리허설은 [운영 전환 순서](ACTIVATION_PLAN.md)에 있다.

## Migration authority

Core는 JPA ddl-auto=validate와 Flyway baseline-on-migrate=true/baseline-version=0 설정을 사용한다.
이는 실행 DB가 migration 0 상태이거나 Go에서도 자동 baseline해도 된다는 증거가 아니다.
Core 전체 migration 번호에는 다른 feature가 섞여 있다. 기존 Flyway history 파일을 삭제·수정하거나
새 Go 도구에서 V1부터 재생하지 않는다. source SHA-256을 Flyway checksum으로 비교하지 않는다.

두 대안을 인계 spike에서 비교한다.

| 대안 | 장점 | 필요한 증거 |
|---|---|---|
| 기존 history를 보존한 단일 migration authority | 의존 순서·기존 checksum 유지 | 실행 책임 인계, Core가 Trading DDL을 재실행하지 않음 |
| Go 전용 history + 검증된 baseline, 기존 history read-only 보존 | 이후 Go DDL 수명 독립 | catalog·기존 history의 일치 증명, 공통 DDL 동시 실행 차단 |

아직 도구/대안을 선택하지 않았다. 어떤 방식이든 TradingRecord/Analysis 파일 소유권과 서비스 전체
실행 순서를 명시한다. 신규 번호는 최대 번호만 보고 임의 선정하지 않고 적용 authority와 먼저 합의한다.
빈 DB 생성 경로와 기존 DB upgrade 경로는 별개로 검증한다.

## 인계 전 read-only 조사

- 실제 DB identity·schema/search_path·PostgreSQL 버전·extension 확인. credential은 증적에 기록하지 않음.
- migration history의 version/script/checksum/success와 source를 비교. 사용자 DB에 자동 repair 금지.
- table/column/type/default/NOT NULL/unique/partial index/FK/trigger/function을 catalog에서 대조.
- Member owner FK와 cascade, Core 회원 탈퇴 시 Go 삭제 연계, schema usage/role 권한 확인.
- ID 생성기·BIGINT/UUID/TEXT·sequence 및 시간/decimal/json 의미와 V8/V9/V17 상태 확인.
- 실행 중 Run/attempt/unknown create/lease/ACK/staging·deletion checkpoint와 key/object 위치 조사.

이 목록은 실행 계획이며 실제 사용자 데이터 값이나 연결 정보를 문서에 복사하지 않는다.

## 인계 순서

1. 복구 가능한 backup/restore 절차와 migration authority를 확정하고 integration DB에서 리허설한다.
2. Core Trading Review의 신규 접수·Worker를 중단한다. 기존 transition pause/advisory gate의 역할을
   인계 절차에 반영하되 Go가 Kotlin advisory lock을 자동으로 공유한다고 가정하지 않는다.
3. 진행 중 작업을 완료·재개·명시 종료 대상으로 분류한다. unknown create는 기존 Compute key로
   조회하며 새 key/job를 임의 생성하지 않는다. claim lease/attempt identity를 보존한다.
4. DB schema·history 검증과 필요한 신규 Analysis/Reprocessing DDL을 적용한다. Member DDL을 인계하지 않는다.
5. Object/DEK·grant signing/TTL와 DB 권한을 검증한다. 단기 grant 만료는 기존 update/attempt 계약으로 복구한다.
6. Go를 기동하고 저장·접수·발행·삭제·ACK 검증, 새/기존 데이터 조회를 수행한다.
7. 초기 Core 인증/중계 연결을 활성화하되 기존 Core 업무/Worker는 계속 비활성화한다.

Core/Go dual-write는 요구하지 않는다. 중단 배포라도 기존 outbox·Compute terminal TTL과 unknown
submission은 사라지지 않으므로 checkpoint를 보존한다.

## 실패 복구

- 신규 쓰기 전 실패: Go 중단, 자원/권한 원복과 baseline 확인 후 검증된 이전 경로를 복구한다.
- 신규 Go 쓰기 후: 이전 Kotlin이 새 schema/state/pin을 읽을 수 있는지 증명 전에는 Core Worker를
  재기동하지 않는다. forward fix 또는 검증된 restore를 선택하고 작업 유실/중복을 대조한다.
- schema downgrade가 immutable Revision/result의 삭제·재작성으로 이어지면 자동 수행하지 않는다.
- 실패해도 tombstone·idempotency·ACK receipt를 버리고 재접수하지 않는다. 현재 영속 상태로 복구한다.

## 완료 기준과 미실행

기존 ID/hash/pin/count provenance 유지, source와 실제 catalog/history 일치, 새/기존 lookup,
교차 Tx rollback, 삭제/발행 경합, Worker restart, 동일 ACK replay 증거가 필요하다.
정적 문서 검토와 [격리된 Tx spike](TRANSACTION_SPIKE.md)를 수행했다. 기존 DB의 실제
catalog/history 조사·restore·migration replay·서비스 E2E는 미실행이다.

## 공유 DB 복구 범위

기존 PostgreSQL은 Core/Compute 데이터도 공유한다. Trading Review backup으로 전체 DB를
복원하면 다른 서비스의 신규 데이터까지 되돌릴 수 있으므로 이를 Go 단독 rollback으로 수행하지
않는다. 검증된 table/object 단위 복구·forward fix 또는 모든 소유 서비스가 합의한 전체 복구를
구분한다. FK·공유 key·migration history를 포함한 복구 범위와 시점을 사전에 확인한다.
실제 사용자 DB restore는 별도 명시 승인과 검증된 절차가 필요한 운영 작업이다.

source inventory는 특정 Core revision의 역사적 조사다. 후속 Core 변경에 자동 갱신되거나 실제
DB와 계속 일치한다고 가정하지 않는다. 인계 직전 drift를 재조사하고 catalog/history evidence를 남긴다.

## Account/Book read adapter 사전 관측

[profile](account-book-schema-profile.json)과 [검증 기록](ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md)에
integration public catalog의 Account/Book/tombstone column·제약 관측을 추가했다. 업무 data는 읽지 않았고
DDL/DML/migration도 실행하지 않았다. public Flyway history는 관측되지 않았다. 실제 인계 DB와 다른
schema/history 설정·baseline 승인·FK/삭제 연계 인계는 남아 있다. 이 증거를 전체 이관 완료로 사용하지 않는다.

## Filename 장부 후속 조사

[조사 기록](OWNER_QUERY_HANDOVER_REVIEW.md)과 [증적](owner-query-handover-evidence.json)에서
public.integration_core_trading_migrations(V1~V10)와 Core global source(V1~V21)를 대조했다.
이 filename-only 장부는 Flyway checksum을 증명하지 않는다. SQL과 장부 INSERT의 commit 간격,
다른 test schema의 history, source feature와 DDL 소유권 차이를 구분한다. 자동 재실행/baseline 없이
실제 인계 DB history/catalog/데이터·authority·복구 증거를 확보한다.

## E01/E02 환경 구분 후속

[로컬 조사](ENVIRONMENT_HANDOVER_REVIEW.md)는 Core 설정 후보/integration의 서로 다른 snapshot이다.
Core 후보의 TR 부재를 빈 전체 DB로 해석하거나 integration fixture를 실제 legacy DB로 대신하지 않는다.
source 32개 legacy TR table과 Compute table 소유권·filename 장부·Core의 모든 TR writer 배제를
[후속 절차](../docs/design/account-book-storage/environment-handover.md)로 연결했다. 기존 두 migration authority 후보는 유지하며,
실제 target/history·소유권·backup/복구·최소 권한·설치/upgrade 리허설 전에는 baseline/도구/seed를 선택하지 않는다.
