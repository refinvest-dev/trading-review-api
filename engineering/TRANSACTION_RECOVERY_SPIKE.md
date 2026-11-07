# Transaction 장애·복구·DB 재시도 실험

검증일: 2026-11-07. [Tx 비교](TRANSACTION_SPIKE.md), [모듈·Guard](SCOPE_GUARD_SPIKE.md),
[입력·queue](INPUT_QUEUE_SPIKE.md)의 후속으로 G01의 장애/재시도 증거를 보강한다.
제품 wire·migration·상태 전이·ACK 정책을 바꾸지 않는다. context ADR-073은 계속 초안이다.

## 검증 방법의 차이

기존 commit_test.go는 실제 commit 뒤 test seam에서 오류를 반환하는 모사였다.
이번 [transport_test.go](../experiments/transactions/internal/txscope/transport_test.go)는 pgx의
DialFunc가 연 **실제 loopback TCP socket의 net.Conn wrapper**에서 write를 차단하거나 backend
응답을 pgx에 전달하지 않는다. PostgreSQL과의 실제 송수신·driver 오류·pool 처리를 검사한다.

- commit 전 write 차단: SQL COMMIT을 보내기 전에 socket을 닫는다.
- commit 응답 유실: server CommandComplete(COMMIT)와 ReadyForQuery(idle)를 읽되 pgx에는
  전달하지 않고 EOF로 연결을 끊는다. 이후 별도 connection에서 durable key를 확인한다.
- commit 이후 취소: 같은 server 완료 지점에서 request Context도 취소한다.
- rollback 장애: 요청 write 차단 또는 server ROLLBACK 응답 유실을 주입한다.
- rollback 정리 timeout: 실제 ROLLBACK 응답을 받은 뒤 driver에게 주지 않고 cleanup deadline까지
  socket read를 대기시킨다. 취소된 request Context와 정리 Context를 분리해 확인한다.

프로세스·방화벽·router를 중단한 검증은 아니다. plaintext loopback용 시험이며 TLS/proxy·서버
crash·OS 전원·storage durability/복제 장애를 검증하지 않았다. startup/auth payload는 fault를
arm하기 전에 정상 처리하며 캡처·출력하지 않는다. control frame 길이는 1 MiB 이하로 제한한다.

## 발견한 문제와 수정

최초 전체 실행에서 cleanup deadline 검사 1개가 실패했다. driver/transport 경로가 deadline 뒤
EOF를 반환해 cleanup budget의 원인이 반환 오류에서 사라졌다. Runner가 다음을 함께 보존하도록
수정한 뒤 전체 검사를 다시 실행했다.

1. 원래 callback 오류 또는 취소 원인.
2. `ErrRollbackCleanup`과 driver 오류.
3. cleanup Context의 deadline/cancel 원인.

panic에서는 반환 error가 호출자에게 전달되지 않는다. cleanup observer를 통해 실패를 관측하고
원래 panic 값은 그대로 전파한다. observer는 신뢰된 기술 callback이며 신속히 반환하고 panic이나
DB I/O를 수행하면 안 된다. observer 자체 장애를 격리하는 완성된 logging subsystem은 아직 없다.
현재 prototype의 observer는 선택 설정이며 production 조립에서는 반드시 연결해야 한다.

추가 source/정본 대조에서 기존 commit classifier가 SQLSTATE class 40 전체를 확정 abort로
취급하는 점도 수정했다. 이 class에는 40003(statement_completion_unknown)이 포함된다.
명시된 abort 40001/40P01과 constraint class 23·ErrTxCommitRollback만 known-abort로 구분하고,
40003은 UNKNOWN으로 유지한다. 이 회귀 검사는 실제 commit 뒤 오류 코드를 주입한 **분류 seam**이다.
서버가 40003을 자연 발생시킨 실험과 실제 transport 장애 검사를 혼동하지 않는다.

## 실제 DB-only retry

[dbretry](../experiments/transactions/internal/dbretry/retry.go)는 명시적 opt-in 시험 helper다.
`40001`/`40P01`만 대상으로 새 Runner transaction에서 **조회·판단을 포함한 callback 전체**를 재실행한다.
UNKNOWN·cleanup 실패·취소/deadline·소진 budget이 오류 tree에 있으면 SQL retry code가 함께 있어도
재실행하지 않는다. unique violation/일반 validation·transport 오류를 범용 재시도하지 않는다.

- Deadlock: 두 Tx가 서로 다른 row를 먼저 잡고, channel barrier 뒤 반대 row를 요청한다.
  실제 PostgreSQL `40P01`이 하나 발생하고 실패한 Tx만 새 Tx로 실행된다.
- Serialization: 두 SERIALIZABLE Tx가 같은 값을 읽은 뒤 갱신을 시도한다. 실제 `40001` 발생 후
  새 Tx가 최신 값을 다시 읽고 갱신한다.
- 각 시도에서 txid_current와 표본 event를 저장한다. 실패 시도 event는 rollback되고 마지막
  성공 Tx ID만 남는다. 최종 counter/event는 각각 2개여서 중복 효과·lost update가 없다.
- budget 검사는 server의 명시적 RAISE SQLSTATE 40001을 사용한다. 이 사례는 실제 충돌 검사가
  아니라 지속 실패/예산 소진을 위한 DB fault 주입이다.

외부 I/O를 포함한 Use Case를 재시도하는 helper가 아니다. callback의 replay safety, 새 capability
binding·Aggregate 복원은 caller 책임이다. 이 시험의 두 번 시도에는 backoff가 없으며 production
retry 횟수·deadline·jitter 정책으로 채택하지 않는다.

## 실행 결과

Go 1.27.3, pgx v5.12.0, Windows amd64 일반 실행, PostgreSQL 17을 사용했다.
loopback `refinvest_integration`의 실행별 임시 schema만 생성·제거했다. fault pool은 그 pool의
설정을 복사해 사용하며 기존 서비스 table/history·DB 설정·다른 backend를 종료하지 않는다.

```text
gofmt -w 변경 Go 파일
go vet ./...
TRADING_REVIEW_REQUIRE_DB=1 / CGO_ENABLED=0
go test -count=1 -timeout=3m -json ./...
```

환경 변수 표기는 shell별 설정을 생략했다. 최종 결과는 **80 pass event(부모 8개 포함), 말단 검사
72개, test skip/fail 0개**다. 이전 64개와 새 16개를 포함한다. 최초 실패와 수정 후 실행 로그를
로컬에서 구분했으며 실패를 성공으로 재분류하지 않았다.

| 시나리오 | 실제 결과 |
|---|---|
| COMMIT 요청이 전송되지 않음 | UNKNOWN, callback 1회, backend 종료 후 durable key 없음 |
| server COMMIT 응답을 pgx에서 숨김 | UNKNOWN, callback 1회, durable key 1개 |
| server COMMIT 이후 request 취소 | 취소와 UNKNOWN, durable key 1개; 취소를 rollback으로 해석하지 않음 |
| ROLLBACK 요청/응답 유실 | 원래 callback 원인 + cleanup 실패, 자동 재시도 없음, row 없음 |
| panic 중 rollback 응답 유실 | 원래 panic 유지, cleanup observer 호출, 종료 scope 재사용 거절 |
| 취소된 request + rollback 응답 stall | 독립 cleanup budget으로 실제 I/O, deadline 원인도 보존 |
| fault 이후 pool 재사용 | acquired connection 반환, 이전 backend 종료, 새 backend PID로 정상 조회 |
| 실제 deadlock/serialization | 각 1개 실제 충돌, 총 callback 3회, 시도별 새 Tx ID, counter/event 각 2개 |
| 지속 server abort | 두 시도 뒤 budget 소진, 모든 partial event rollback, 추가 재시도 불가 |
| 시도 사이 취소 | callback 1회 뒤 중단 |
| UNKNOWN/cleanup/취소/budget + retry SQLSTATE | 보수적으로 재시도 금지 |
| 잘못된 budget | transaction 시작 안 함 |
| SQLSTATE 40003 | classification seam에서 UNKNOWN 유지, 실제 committed row 확인 |

fault 후 absence 판정은 테스트가 소유한 이전 backend의 종료까지 확인했다. 일반 서비스에서
새 connection의 단순 SELECT가 0건이라는 이유만으로 미완료 Tx의 향후 commit을 부정할 수는 없다.
동일 멱등 key의 unique/fence 경쟁을 해소하고 권위 DB 상태를 확인하는 복구가 필요하다.
생산 환경의 정확한 복구 API/보관·HTTP 오류는 기존 정본 및 후속 wire 설계의 범위다.

기존 [CI](../.github/workflows/transaction-spike.yml)가 새 시험 package도 포함해 Linux PostgreSQL
17과 race를 실행한다. 원격 성공 여부는 PR의 실제 head SHA와 Actions 증적으로 확인한다.
과거 Windows race loader 오류는 별도이며 이번 로컬 일반 실행을 race 성공으로 간주하지 않는다.

## 결정에 미치는 영향

Tx-bound module capability와 composition 전용 명시 scope를 [ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md)의
Go 구현 방향으로 채택한다. 모듈 내부 은닉·교차 원자성·scope 수명·장애 분류·DB-only retry의
prototype 증거가 쌓였기 때문이다. 실제 production Runner·API/Worker 구현·운영 전 검증 완료는 아니다.
G02~G06·ADR-073의 다른 미확정 계약도 이 결정으로 닫지 않는다.

production 포팅에는 기본 isolation/cleanup·observer 설정 검증, 실제 idempotency recovery/fencing,
환경별 TLS/proxy/네트워크·shutdown 검증과 전체 아키텍처 CI가 남아 있다.

## 근거

- [PostgreSQL 17 serialization failure handling](https://www.postgresql.org/docs/17/mvcc-serialization-failure-handling.html)
- [PostgreSQL 17 protocol messages](https://www.postgresql.org/docs/17/protocol-message-formats.html)
- [PostgreSQL 17 error codes](https://www.postgresql.org/docs/17/errcodes-appendix.html)
- pgx v5.12.0의 tx.go Commit/Rollback, pgxpool/tx.go release, pgxpool/conn.go의 실패 connection
  Destroy 경로를 source로 대조했다. [고정 버전 source](https://github.com/jackc/pgx/tree/v5.12.0)
