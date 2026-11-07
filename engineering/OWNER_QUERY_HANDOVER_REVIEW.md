# Owner Query 계약·DB 이력 조사

이번 변경은 [18번 설계](../docs/architecture/18-owner-query-contract-handover.md)의 검토/조사 단계다.
runtime 코드·기존 DB schema/data·migration/baseline을 변경하지 않는다.

## 조사 대상과 방법

- Core source revision은 [증적 JSON](owner-query-handover-evidence.json)의 coreRevision에 고정한다.
- 모든 feature의 migration 파일을 Git revision에서 읽고 global version 순으로 정렬했다. Git blob ID와
  Git bytes SHA-256을 기록해 Windows checkout의 CRLF와 구분한다.
- loopback refinvest_integration만 허용하고 READ ONLY / REPEATABLE READ Tx로 catalog·public 장부와
  Account/Book 상태별 count만 조회했다. 리소스 ID/owner/name/credential은 수집하지 않았다.
- 다른 schema의 history는 relation 존재만 관측했다. row/history를 public의 적용 증거로 재사용하지 않는다.
- production/실제 인계 DB를 조회하지 않았고 DDL/DML·Flyway migrate/repair/baseline은 실행하지 않았다.

## 관측 결과

- Core `272b6b90bb1136ad598ab8eb8f70ec8aa6228c6b`의 global source migration은 21개(V1~V21)다.
- public 장부 `integration_core_trading_migrations`에는 10개(V1~V10)가 기록되어 있다.
- source의 V11~V21 filename 11개는 장부에서 확인되지 않았다. 장부에는 checksum이 없다.
- public.flyway_schema_history는 관측되지 않았고 다른 test schema의 history relation만 관측했다.
- 상태별 count는 Account ACTIVE 68개, Book ACTIVE 84개이며 ARCHIVED는 이 integration snapshot에서
  관측되지 않았다. production/실제 인계 데이터에 대한 결론은 아니다.
- DDL/DML·baseline/repair/migrate는 실행하지 않았다. 현재 적용 판단은 NO_GO다.

장부의 filename이 source와 같아도 당시 실행 bytes/checksum이 같다는 증거가 아니다. 미기록된 SQL이
실제로 미적용됐다는 증거도 아니다. Hibernate/manual SQL로 이미 생긴 object가 있을 수 있으므로
누락 파일 자동 적용, sourceCount를 DB version으로 사용, 임의 baseline/repair를 하지 않는다.
현재 initializer는 SQL 적용과 장부 INSERT를 별도 psql 호출로 실행하므로 두 commit 사이 장애도
가능하다. 이는 integration harness의 별도 개선 사항이며 이번 감사에서 initializer를 실행하거나
고치지 않았다. Git bytes SHA-256은 Flyway의 migration checksum 값과 동일한 알고리즘이라고 주장하지 않는다.

## Source 소유권

전체 source는 global V1~V21이다. TradingReview feature의 15개 파일과 Core 유지 대상 6개 파일을
분리했다. V11/V21은 Backtest, V12/V19는 Auth, V18은 Subscription, V20은 Strategy다.
V1은 TradingReview 디렉터리에 있어도 Member 생성문이 섞인 bootstrap SQL이다. Go migrator로 복사해
재실행하지 않는다. FK/column의 서비스 소유권과 실제 DDL authority를 파일 위치와 별도로 검토한다.

Core의 baseline-on-migrate=true/version=0은 현재 startup 설정이며 승인된 Go baseline 값이 아니다.
CoreSchemaMigrationTest/Flyway 테스트가 전체 21개를 대상으로 하는 것은 source 검증 범위다.
다른 test schema의 Flyway history가 public이나 실제 인계 DB의 적용 이력이 되지는 않는다.

## 적용 전 증거와 복구

1. 실제 인계 DB/schema·현재 history 종류/위치·권위 migrator·연결 사용자 권한을 명시한다.
2. historical Git SQL bytes/checksum과 실제 history를 대조하고 불명확한 항목은 별도 drift로 남긴다.
3. Trading Review table/index/check/FK/trigger/function·Core 참조·데이터 제약을 검증한다. 삭제/발행/ACK와
   진행 Run/lease/grant/key 상태는 기존 DB 인계 계획의 범위로 유지한다.
4. 기존 Core history/SQL을 보존하면서 새 Go history를 어떻게 시작할지 승인 가능한 marker/검증 계획을 만든다.
   이때 Core 소유 DDL과 Go 대상 변경을 명시적으로 분리한다.
5. 적용 전 backup·서비스별 복구 범위·Core auth/다른 업무에 미치는 영향·Go 신규 write 이후 되돌릴 수
   있는 조건을 리허설한다. 공유 DB 전체 restore를 단순 rollback으로 취급하지 않는다.

현재 결론은 baseline/migration **적용 보류**이며 재시도 가능한 감사 자료를 마련한 상태다.
실제 schema/데이터의 동등성을 아직 증명하지 않았으므로 restore·Core writer 재개도 수행하지 않는다.

## 재조회 SQL

접속 대상이 loopback refinvest_integration임을 확인한 전용 연결에서 실행한다.
아래는 읽기 전용 예제이며 migration/baseline 적용 명령이 아니다.

```sql
BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SELECT current_database(), current_setting('transaction_read_only');
SELECT n.nspname, c.relname
FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE c.relkind='r'
  AND c.relname IN ('flyway_schema_history','integration_core_trading_migrations');
-- public relation이 존재하는지 확인한 뒤 해당 SELECT만 실행한다.
SELECT filename FROM public.integration_core_trading_migrations ORDER BY filename;
SELECT status, count(*) FROM public.trading_accounts GROUP BY status;
SELECT status, count(*) FROM public.trading_books GROUP BY status;
COMMIT;
```

## 검증 기록

Go 문서 상대 링크/fence/공백·JSON 구조·21개 Git source hash와 장부 대조를 검사했다. 로컬에서
Go PostgreSQL/race를 다시 실행하지 않았으며 PR의 실제 Actions 결과와 구분한다. context에는 초안 schema 참조,
credential AND, 16개 response 예제와 위험한 계약 변경 거절 검사를 별도로 추가한다.
서명/Member authority/HTTP·migration 실행·서비스 E2E 검증은 후속이다.
