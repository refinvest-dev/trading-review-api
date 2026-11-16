# Receipt 저장·Tx 격리 SQL 검증

검증일:2026-11-16. 상태: **선택한 synthetic 기술 범위 구현·실제 PostgreSQL 검증 완료**. 업무 Store/Use Case·API·운영 migration을 구현한 것은 아니다.
source commit `00f02a8f8a537b1038a6b11f4426eb69fec63ff7`의 [fixture](https://github.com/refinvest-dev/trading-review-api/blob/00f02a8f8a537b1038a6b11f4426eb69fec63ff7/experiments/receiptstorage/fixture_test.go)·[SQL unit](https://github.com/refinvest-dev/trading-review-api/blob/00f02a8f8a537b1038a6b11f4426eb69fec63ff7/experiments/receiptstorage/store_test.go)·[경합](https://github.com/refinvest-dev/trading-review-api/blob/00f02a8f8a537b1038a6b11f4426eb69fec63ff7/experiments/receiptstorage/concurrency_test.go)·[수명](https://github.com/refinvest-dev/trading-review-api/blob/00f02a8f8a537b1038a6b11f4426eb69fec63ff7/experiments/receiptstorage/lifecycle_test.go)·[읽기](https://github.com/refinvest-dev/trading-review-api/blob/00f02a8f8a537b1038a6b11f4426eb69fec63ff7/experiments/receiptstorage/read_test.go)를 고정한다.
[최초 계획](../docs/design/workflow-receipt-storage/sql-verification-plan.md)·[실험 README](../experiments/receiptstorage/README.md)·[ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md)을 따른다.
실제 source는 test-only package이며 production은 experiments를 import하지 않는다. Context 정책/OpenAPI/hash/vector·runtime Runner/업무 구현·다른 저장소는 변경하지 않았다.

## 실행 환경과 결과

| 검사 | 실제 결과 |
|---|---|
| local 환경 | `go version go1.27.3 windows/amd64`·Windows·CGO_ENABLED=0·PostgreSQL 16.4 |
| DB 경계 | DB-required·loopback refinvest_integration·실제 DB 이름 확인·test별 고유 tr_tx_* schema·등록된 cleanup |
| 신규 실험 | 13개 test group·36개 subcase, 실패0/skip0. package 22.724초는 이번 실행 관측이며 성능/SLO가 아님 |
| build/vet | go build ./cmd/...·go vet ./... 통과 |
| 기존 회귀 | internal/architecture·internal/platform/database·TestExperimentsStayIsolated 통과 |
| format | 신규5파일 clean. Windows 전체 검사에서 기존20파일의 CRLF 차이 발견; Git 원본/LF gofmt 결과와 동일함을 읽기 전용 확인, 기존 파일 미수정 |
| module | 기존 go.sum CRLF의 tidy -diff 차이를 확인. Git 원본의 LF 사본과 -modfile로 tidy -diff 통과, 실제 go.mod/go.sum 변경 없음 |
| race/다른 DB major | local race는 미실행. 기존 Linux CI는 PostgreSQL17 service·DB-required·전체 race 검사를 실행; 결과는 해당 PR 정확 head check를 별도 확인 |

실제 명령은 환경에 test DB URL/REQUIRE_DB=1을 전달해 실행했고 credential/URL은 로그에 노출하지 않았다.

```sh
go test -json -count=1 -timeout=90s ./experiments/receiptstorage
go build ./cmd/...
go vet ./...
go test -count=1 -timeout=90s ./internal/architecture ./internal/platform/database
go test -count=1 -run '^TestExperimentsStayIsolated$' ./experiments/transactions
```

## 계획 대비 확인한 성질

| 계획 | 실제 관측/검증 | 남은 범위 |
|---|---|---|
| 빈 key 동시 접수 | first Tx hold→try-lock false→pg_blocking_pids 관계→commit 뒤 별도 lookup statement에서 같은 incarnation; slot/ledger1개·동일 txid | 실제 request/descriptor/capsule 의미·UNKNOWN 복구 |
| advisory 충돌 | 다른 synthetic tag에 같은64bit fixture key를 주면 대기만 추가되고 서로 다른 slot2개 유지 | 실제 HMAC/tag/고정 byte→signed64·전용 key-space·여러 key 정렬/vector |
| profile 잠금 | SHARE는 비-key profile UPDATE를 막고 KEY SHARE 대조는 reader hold 중 UPDATE commit 허용 | 운영 회전/drain·권한·실제 profile row 비용 |
| stale/mode | namespace lock이 다른 Tx에 잡힌 동안에도 stale epoch/MAINTENANCE는 먼저 거절, 새 slot/ledger 없음 | 실제 KMS/epoch/codec 준비·회전 custody |
| FK/CHECK | owner/op 복합 FK·missing parent·parent RESTRICT·No-Run 참조 CHECK의 실제 SQLSTATE23503/23514와 앞선 marker rollback | 실제 Run/Member/Book/control 물리 FK·암호문 내부 불변식 |
| retirement | payload/CAS/marker 세 지점의 오류·취소·원 panic 전파에서 전체 rollback. CAS0도 앞선 DML rollback; 성공 시 lookup 예약 유지·slot/marker 같은 txid | 실제 deletion Guard/claim·범위/근거·부분 Object purge |
| release/ABA | payload/현재 모든 control/anchor/revision 확인·별도 control 대기 후 현재값 재검증·alias/slot/marker 실패와 CAS0 rollback·purge 뒤 marker 생존·같은 version의 새 incarnation 보호 | 실제 control/lease/overlap/remediation·ADR-081180일/복구 정책 |
| bounded read/수명 | 제한된 Tx Scan page·missing/closed/foreign pool/nested/cancel 거절·일반 Pool Rows의 early Close/취소·연결 반환 | Tx-bound streaming Query/Rows API·대형 payload/heap/plan |

동시 Tx는 같은 pool의 독립 connection이고 callback의 SQL은 같은 goroutine에서 순차 실행했다. 임의 sleep/응답 시간으로 lock 여부를 판정하지 않았다.
일반 Pool Rows 검증과 Tx-bound Scan 검증은 다른 경로다. 현재 Scope의 streaming Query/Rows 지원을 구현했다고 하지 않는다.

## 증거 경계와 후속

fixture의 incarnation/tag/payload는 synthetic text이며 UUID/실제 crypto 보안·회원/Book/source·실제 Run을 나타내지 않는다. minimal control/work marker도 업무 Aggregate/새 Workflow Engine이 아니다.
control-only updater는 현재 row 대기/재검증 대조이며 모든 production writer·FK/trigger 잠금 graph를 대표하지 않는다. 실제180일 만료·Raw-only·삭제 count/closure/actual absence는 검증하지 않았다.
callback 오류/취소/panic을 commit 응답 유실/UNKNOWN으로 바꾸어 해석하지 않는다. 실제 UNKNOWN fault/원 operation replay·DB history·단일 writer/키/ID·backup restore는 별도다.
실제 source/Compute/Storage·HTTP/JWT·부하/EXPLAIN·heap·새 E2E는 미실행이다. fixture DDL을 migration으로 승격하거나 기존 DB를 초기화하지 않았다.
다음은 이 근거를 실제 첫 Use Case의 좁은 Store/Guard/멱등 경계에 적용하는 단계이며 필요한 Account/Book 정책/DB 인계 조건은 따로 확정한다.
