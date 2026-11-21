# Import pin Origin/archive — PostgreSQL 격리 실험

상태: **test-only SQL/Tx 검증**. [물리 저장 후보](../../docs/design/import-pin-physical-storage.md)의 일부를 실제 PostgreSQL에서 검증한다.
[상세 결과·IPS 범위](../../engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)를 함께 읽는다. production migration/Store/provider·전체 lifecycle 구현이 아니다.
모든 Go 파일은 `_test.go`이며 runtime 공개 API·Port·별도 go.mod를 추가하지 않았다.

## 실행과 소유 범위

Go root에서 실행한다. DB URL은 보호된 환경에서 전달하고 command/로그에 쓰지 않는다.

```text
go test -json -count=1 -timeout=2m ./experiments/importpinorigin
```

`TRADING_REVIEW_TEST_DATABASE_URL`은 loopback의 `refinvest_integration`이어야 한다.
필수 실행에서는 `TRADING_REVIEW_REQUIRE_DB=1`로 부재를 skip으로 숨기지 않는다.
기존 [postgres.Open](../../internal/testsupport/postgres/database.go)이 실제 DB identity/fallback host를 확인하고 고유 schema·별도 pool 두 개를 만든다.
cleanup은 검증한 이름/DB의 **그 schema만** 삭제한다. public·Core/Compute 업무 테이블과 migration/history는 수정하지 않는다.
production Runner의 명시 Tx-bound Scope를 사용하고 각 callback의 SQL은 같은 goroutine에서 순서대로 실행한다.
동시성 test의 worker는 서로 다른 Tx이며 유한 Context·channel/실제 backend 대기 관측·cancel/join을 사용한다.

| 파일 | 실제 역할 |
|---|---|
| schema_test.go | ip_* fixture 관계·FK·원문/크기/SHA CHECK·불변성 trigger. 운영 DDL이 아님 |
| fixture_test.go | 안전한 schema/pool·Runner와 commit 뒤 결과 반환·동시 실행 관측/정리 |
| prepared_test.go | 이미 versioned된 synthetic 파일 준비·단일 profile의 참조/binding 대조. 일반 Schema/신뢰 loader가 아님 |
| store_test.go | test-only namespace/parent/Session/Origin/archive·receipt 읽기·row lock 뒤 GC 재검사 |
| storage_test.go | FK/byte/binding·checkpoint/commit rollback·제약의 한계 |
| concurrency_test.go | 실제 pg_blocking_pids·양쪽 adoption/GC 순서·conflict-to-lock gap·owner별 binding |
| lifecycle_test.go | nullable negative control·원 replay/공유 metadata 보존·fixture block/purge·Tx 수명 |

fixture ID/owner/key/fingerprint는 합성 stand-in이다. Snowflake 발급/legacy ID 인계·인증/권위·실제 요청 hash를 검증하지 않는다.
준비 파일은 [기존 synthetic 공급 fixture](../../scripts/testdata/import-pin-supply/README.md)를 Tx 밖에서 읽는다.
신규 pin 수학 검사는 [Go identity 실험](../importpinidentity/README.md)을 재사용하며 실제 Compute 지원 승인은 하지 않는다.
manifest/evidence/terms의 참조를 대조하지만 모든 V1 Schema·release trust/build/report·복수 profile 선택을 구현한 것은 아니다.

## 관계와 저장 규칙

Session의 nullable native ID는 NULL 또는 자기 ID다. native `(id,owner)`는 Origin을 **NO ACTION/DEFERRABLE INITIALLY DEFERRED**로 참조한다.
Origin은 Session/owner를 즉시 FK로 참조한다. 별도 Aggregate/ID는 없다. request mapping도 Session/owner에 묶인다.
Origin을 지운 뒤 Session을 같은 Tx에서 지우는 fixture purge가 가능하며, Session을 남긴 Origin 삭제는 commit 때 실패한다.
[PostgreSQL 제약](https://www.postgresql.org/docs/16/ddl-constraints.html)의 RESTRICT는 지연할 수 없으므로 NO ACTION과 같다고 가정하지 않는다.

archive는 BYTEA 원 bytes와 count·SHA를 저장한다. [native sha256(bytea)](https://www.postgresql.org/docs/16/functions-binarystring.html) CHECK를 사용하며 pgcrypto 설치를 요구하지 않는다.
동일 digest 충돌도 byte_count/bytes/SHA를 다시 대조한다. UPDATE로 기존 내용을 덮어쓰지 않는다.
fixture에는 관측용 txid_current column이 있다. 값 자체가 security proof이거나 생산 schema의 필수 필드인 것은 아니다.
전체 새 저장물의 실제 Tx 관측, 기존 shared row 재사용 뒤의 rollback 보존을 각각 검사한다.

nullable 호환성은 신규 누락 표시 INSERT도 허용한다. 이를 입증한 legacy로 해석하거나 새 writer enforcement를 완료했다고 표시하지 않는다.
FK는 artifact의 역할/profile/policy/원 pin binding을 검증하지 않는다. 직접 잘못된 profile을 쓴 fixture는 commit 가능하며 metadata 읽기에서 거절된다.
실제 writer 권한·역참조 설치/upgrade·원 receipt/legacy decoder는 별도 gate다.

## 잠금·경합과 오류

시험의 admission 순서는 request namespace → Account → Book → 기존 Session 또는 digest 순 archive → native Session/Origin/mapping이다.
archive는 digest 오름차순 FOR UPDATE로 확보한다. GC도 해당 row FOR UPDATE 뒤 **별도 READ COMMITTED 문장**에서 참조를 재조회한다.
GC는 scope/namespace 잠금을 역순으로 획득하지 않는다. 이 fixture 밖 전체 writer/FK/삭제 graph의 완료 증거는 아니다. exclusive adoption의 처리량/운영 lock 정책도 미측정이다.

`INSERT ... ON CONFLICT DO NOTHING`은 안정적인 row 보유권을 주지 않는다. 그 뒤 FOR UPDATE 전 GC가 승리하면 현재 작업은 known-abort/rollback하고 명시적 새 DB 시도에서 같은 bytes를 재사용한다.
errRetry는 이 test-only 알려진 중단을 나타내며 commit UNKNOWN이나 public retry 정책이 아니다. 새 key/ID를 만들거나 범용 자동 재시도를 도입하지 않았다.
직접 stored bytes가 손상된 경우에는 Integrity로 거절한다. 해당 부정 test는 자기 schema의 digest CHECK 하나를 의도적으로 제거해 손상 row를 만들며 실제 SHA collision을 생성한 시험이 아니다.

known key replay는 현재 candidate/provider를 검증하지 않고 저장된 원 manifest/evidence와 pin/binding을 읽는다. actual terms bytes·과거 Compute binary를 새 실행 승인처럼 요구하지 않는다.
신규 준비의 파일 I/O는 Tx 밖이며 callback에서는 보유 bytes의 대조와 SQL만 수행한다. 실제 거대 저장값/streaming·loader heap/latency 수용은 이 fixture 검사 범위가 아니다.
raw-only flag는 원 receipt/Origin을 보존한다. full fixture purge의 Book block은 late admission을 막는 시험 장치이며 실제 Generation/Tombstone·purge checklist/권한 철회 구현이 아니다.
