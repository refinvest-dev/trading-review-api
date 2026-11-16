# Receipt storage SQL experiment

Go의 receipt 물리/잠금 후보를 검증하는 **test-only 실험**이다. 업무 Store/Use Case·API·migration·Workflow engine을 추가하지 않는다.
[실험 계획](../../docs/design/workflow-receipt-storage/sql-verification-plan.md)·[SQL 후보](../../docs/design/workflow-receipt-storage/sql-and-lock-plan.md)·[ADR-0001](../../docs/adr/0001-transaction-bound-capabilities.md)을 따른다.

## 환경과 실행

기존 `internal/testsupport/postgres.Open`이 실제 loopback `refinvest_integration`을 확인하고 매 test에 고유 `tr_tx_*` schema를 생성/정리한다.
환경 변수 `TRADING_REVIEW_TEST_DATABASE_URL`과 `TRADING_REVIEW_REQUIRE_DB=1`을 설정한 뒤 실행한다. DSN/credential은 문서나 로그에 기록하지 않는다.

```sh
go test -count=1 -timeout=90s ./experiments/receiptstorage
go test -race -count=1 -timeout=3m ./experiments/receiptstorage
```

두 번째 명령은 race 지원 C toolchain이 필요하다. 기존 Go CI는 PostgreSQL17·DB-required·race 모드로 전체 package를 실행한다.
DB가 없어서 skip된 run은 성공 증거가 아니다. 개발/운영 DB reset·public schema DDL·Flyway baseline/repair를 수행하지 않는다.

## 실험 구조

| 파일 | 검증 역할 |
|---|---|
| `fixture_test.go` | 실제 Runner/Scope·unique schema·synthetic relation·유한 context/cleanup·독립 Tx job·채널 barrier/pg_blocking_pids |
| `store_test.go` | test-only SQL write unit. profile SHARE→namespace xact fence→lookup/slot→control·payload/CAS/marker |
| `concurrency_test.go` | 빈 key 동시 접수·현재 lookup snapshot·advisory 충돌·SHARE/KEY SHARE 대조·stale epoch·control 재검증 |
| `lifecycle_test.go` | 복합 FK/CHECK·오류/취소/panic rollback·retirement/예약 유지·control/clock/실제 payload 부재·release/ABA |
| `read_test.go` | Tx-bound bounded Scan·누락/종료/다른 pool/중첩 거절·일반 read-only Rows/Close·연결 반환 |

모든 Tx callback의 SQL은 같은 goroutine에서 순차 수행한다. 동시 시험은 같은 pool의 별도 Tx/connection이다. `Other` pool은 음성 사례에만 사용한다.
실제 대기는 `pg_blocking_pids`와 channel barrier로 관측하며 임의 sleep/지연 시간으로 판정하지 않는다. Ticker는 유한 lock 관측 polling에만 사용한다.
advisory lock 값은 test별 무작위 fixture다. 서로 다른 tag에 같은 값을 주는 충돌 대조만 수행하고 실제 HMAC/tag→signed64 변환·key-space/vector를 정의하지 않는다.
control-only updater는 현재 row 재검증을 위한 fixture이며 모든 production writer 잠금 순서의 모델이 아니다.

## 증거의 한계

- slot incarnation/tag/payload는 synthetic text이며 실제 UUID·HMAC·KMS·암호화 codec이나 source/Run/Member 소유권을 검증하지 않는다.
- 원 decision의 실제 descriptor/Config 비교·Run/control FK·권한·lease·삭제 count/closure·raw-only·overlap/remediation은 구현하지 않는다.
- eligibility clock은 fixture의 현재 상태/revision/eligible_at 조건이다. ADR-081의 실제180일 계산·복구/삭제 완료 수용이 아니다.
- marker가 slot purge 뒤 생존하는 것은 보존 관계의 증거다. 완전한 원 operation replay·UNKNOWN 복구를 구현한 것은 아니다. missing을 신규 claim으로 처리하지 않는다.
- 기존 Scope는 Scan/Exec만 제공한다. Tx 안의 페이지는 제한된 subquery+Scan이며 별도 streaming Query API를 도입하지 않는다. Rows/Close 시험은 일반 read-only Pool 경로다.
- 실제 commit 응답 유실/UNKNOWN·EXPLAIN/처리량·heap/production 부하·전체 writer/trigger·HTTP/Compute·운영 인계/E2E는 별도다.

fixture SQL은 migration으로 복사하지 않는다. 실행 결과와 남은 조건은 [검증 기록](../../engineering/RECEIPT_STORAGE_SQL_SPIKE.md)에 남긴다.
PostgreSQL [row/advisory locks](https://www.postgresql.org/docs/17/explicit-locking.html)·[pg_blocking_pids](https://www.postgresql.org/docs/17/functions-info.html)와 실제 관측을 구분한다.
