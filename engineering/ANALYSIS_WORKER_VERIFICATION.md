# Analysis Worker 모드 격리 구현·실제 Compute 확인 (U5)

[D9](../docs/design/analysis-worker/preparation-deadline-and-leases.md)의 U5다.
[U1](ANALYSIS_INPUT_STORE_VERIFICATION.md)~[U4](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)의 조각을 기본 off인 Worker 모드로
연결하고 실제 Compute와 확인했다. **운영 활성화는 하지 않았고 분석 접수를 열지 않는다.** 결과 poll·검증·발행·ACK가 없어
제출한 Run은 `RUNNING`에서 멈춘다.

후속: [U12](ANALYSIS_PIPELINE_VERIFICATION.md)가 이 모드에 남은 단계를 연결했다. 추가된 필수 설정(`SNOWFLAKE_NODE`)·연결 수·경보와 필요한 migration은 그 기록을 따른다. 아래는
U5 당시의 상태다.

대조 기준: Context `3106d56`(ADR-105·106), Compute `f7f6332`.

## Worker 모드

`TRADING_REVIEW_WORKER_MODE=analysis`. 접두사는 `TRADING_REVIEW_ANALYSIS_WORKER_`다.

| key | 기본값 | 내용 |
|---|---|---|
| `INPUT_ROOT` | 필수 | 입력 파일 저장소. API의 grant 경로, 삭제 Worker의 `ANALYSIS_INPUT_ROOT`와 같아야 한다 |
| `WORKSPACE_ROOT` | 필수 | Revision 잠금·삭제 표식 root. 삭제 Worker의 `CORE_WORKSPACE_ROOT`와 같아야 한다 |
| `KEY_FILE`, `KEY_VERSION` | 필수 | 파일 DEK를 감싸는 32 byte key. API와 같아야 한다 |
| `GRANT_SECRET_FILE`, `GRANT_BASE_URL` | 필수 | grant token secret(API와 같음)과 API process의 https origin |
| `COMPUTE_ORIGIN`, `COMPUTE_CA_FILE` | origin 필수 | Compute. credential은 `REFINVEST_INTERNAL_API_KEY` |
| `REQUEST_TIMEOUT` | 20초 | Compute 호출 하나 |
| `PREPARE_LEASE`, `SUBMIT_LEASE` | 15분·1분 | 각각 `REQUEST_TIMEOUT`의 3배 이상. 작업 기한은 lease의 90% |
| `INTERVAL` | 5초 | 할 일이 없거나 실패한 뒤의 대기 |
| `SWEEP_INTERVAL` | 1시간 | 임시 파일 sweep과 보류 Run 수 확인. 12시간 이하 |
| `MAX_INPUT_BYTES`, `MAX_PAYLOAD_BYTES` | 100 MiB·100 MiB | 입력 파일 하나(512 MiB 이하), 결과 payload 상한 |
| `PREPARE_CONCURRENCY`, `SUBMIT_CONCURRENCY` | 1·1 | loop 수(1~16). DB 연결은 두 값의 합 + 2 이상 |

값은 log에 남기지 않는다. 파일·root를 열지 못하면 listen 전에 `startup_failed`(`stage=resources`)로 끝난다.

job은 준비 loop, 제출 loop, upkeep 하나다. 정규화 Worker의 job loop를 공용 code(`internal/bootstrap/job_worker.go`)로 옮겨
함께 쓴다. 한 loop는 한 번에 최대 20건을 처리하고 `INTERVAL`만큼 쉰다. upkeep은 시작 직후와 이후 `SWEEP_INTERVAL`마다
실행하고 실패하면 `INTERVAL` 뒤에 다시 한다. 종료 신호 뒤에는 새 claim을 멈추고, 진행 중인 단계는 `DRAIN_TIMEOUT` 동안 끝낼 수
있으며 그 뒤 취소한다. 취소된 단계는 아무것도 기록하지 않고 lease 만료 뒤 다시 처리한다. 모든 loop가 끝난 뒤에 pool을 닫고,
끝나지 않으면 `analysis_not_joined`를 남기고 pool을 닫지 않는다.

`PREPARE_CONCURRENCY`는 memory에 올리는 준비 수의 상한이기도 하다. 제출 중 입력 파일이 없어 다시 만드는 작업도 같은
자리를 기다리므로, 긴 준비와 겹치면 제출 기한 안에 만들지 못하고 보내지 않은 채 나중에 다시 한다.

ready는 모든 job의 마지막 tick이 성공해야 `200`이다. 재기동 직후 큰 Revision의 준비가 첫 tick이면 그 tick이 끝날 때까지
`503`이다.

## 운영 경보

ADR-105의 "사람이 확인하는 경우"와 D9-5를 Error log로 남긴다. 새 공개 code·wire는 없다. log에는 아래 고정 code만 있고
Run ID·경로·Compute 응답은 없으므로 대상은 저장 상태에서 찾는다.

| log | 조건 | 대상 |
|---|---|---|
| `analysis_operator_required` `create_held` | Run이 보류된 tick. 이후 upkeep이 `runs`(건수)와 함께 반복 | `trading_analysis_dispatches.status='CREATE_HELD'` |
| `analysis_operator_required` `compute_access_refused` | `401`/`403`·route 없음 | 배포 설정 |
| `analysis_operator_required` `dispatch_defect` | 저장 상태 불일치나 Compute의 server 결함 응답으로 `INTERNAL_ERROR` 종료 | 해당 Run |
| `book_deletion_tick` 등 `analysis_runtime_conflict` | 삭제 Worker의 `DELETION_IDENTITY_CONFLICT`. Warn에서 Error로 올렸다. 보류한 tick에 한 번만 남는다 | 보류된 삭제 요청 |

경보를 받는 수집·알림 도구는 이 저장소에 없다. **`CREATE_HELD`를 확인하고 끝내는 절차의 도구와 권한(D9 G3)은 구현하지
않았다.** 그 전까지 보류 Run은 삭제로만 없어진다.

## API의 입력 grant 경로

U2에서 만든 owner runtime의 `analysisInputGrantsEnabled`·`analysisInputGrantSettings`(기본 꺼짐)를 그대로 쓴다. 접수·상태·목록
route의 Main 선택은 D9가 U5 밖에 두었고 이번에도 추가하지 않았다([후속](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)에서 기본 꺼짐으로 더했다). API 기본값은 health-only다.

## 수용 기준 결과

2026-12-24 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17).

| ID | 결과 | 근거 |
|---|---|---|
| AIW-A25 | 통과 | 아래 [A25](#a25-시작readydrain종료) |
| AIW-A26 | 통과(로컬 process. integration의 서비스 E2E는 미실행) | [A26](#a26-실제-compute) |
| AIW-A27 | 측정함 | [A27](#a27-입력-소비-뒤-crash) |
| AIW-A28 | 측정함. 기본값은 확정하지 않았다 | [A28](#a28-큰-revision의-준비) |

### A25 시작·ready·drain·종료

- [Main 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_worker_test.go): Worker Main이 준비·제출해
  Run이 `RUNNING`이 되는 것, crash가 남긴 임시 파일 삭제, `/readyz` `200`, `compute_access_refused`·`create_held` 경보, 종료
  신호 때 진행 중 create는 끝내고 옆의 `SUBMIT_READY`는 선점하지 않는 것, log에 credential·경로·token이 없는 것. root·key·secret·CA가
  없으면 시작하지 않는 것. Compute는 test용 TLS server다.
- [unit test](../internal/bootstrap/analysis_worker_test.go): 경보 code, upkeep, join하지 못한 loop가 있으면 자원을 닫지 않는 것.
  drain 뒤 취소와 새 claim 없음은 [job loop test](../internal/bootstrap/job_worker_test.go).

### A26 실제 Compute

[opt-in test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_compute_test.go)가 Compute API와 analytics
worker를 별도 process(`python -B`)로 띄운다. Compute의 table은 test DB 안의 새 schema에 그 checkout의 migration으로 만든다.
Go API Main(입력 grant 경로)과 analysis Worker Main, fixture CA의 TLS를 쓴다. 접수는 process 안의 접수 capability를 호출했다
(접수 HTTP는 Main이 선택하지 않는다).

```
TRADING_REVIEW_TEST_DATABASE_URL=<loopback refinvest_integration>
TRADING_REVIEW_TEST_COMPUTE_SRC=<Compute checkout>/src
TRADING_REVIEW_TEST_COMPUTE_PYTHON=<Compute .venv의 python>
go test ./internal/modules/tradingrecord/tests/integration/importcreate/ -run RealCompute -v
```

- 접수 → 준비 → create 뒤 Run은 `RUNNING`, job은 `PENDING`, grant 2개가 미소비였다.
- Compute worker를 띄우면 job이 `COMPLETED`(attempt 1)가 됐고 grant 2개(두 role)가 한 번씩 소비됐다. 결과를 받는 쪽이 없으므로
  Go의 Run은 `RUNNING`이다.
- Book 삭제를 접수하고 `book-deletion` Worker Main을 같은 Compute에 붙이면 삭제 요청이 `COMPLETED`가 됐고, 보낸 Run 2개의 job은
  `404 JOB_NOT_FOUND`, 입력 파일은 없었다. U4가 남긴 "Worker Main에서 보낸 Run이 있는 삭제"를 이것으로 확인했다.

CI는 Compute가 없어 이 test를 건너뛴다.

### A27 입력 소비 뒤 crash

Compute worker가 두 파일을 받은 직후 process를 끝내게 하고(exit, release 없음) 새 worker를 띄웠다.

- crash 직후 job은 `RUNNING`, attempt 1, grant 2개 소비.
- 60초 lease 뒤 새 worker가 같은 attempt를 다시 잡았고 소비된 grant라 `INPUT_REFERENCE_EXPIRED`(retryable)로 끝났다.
  crash 후 약 1분에 job은 `PENDING`, `progressStage=RETRY_REQUIRED`, `retryAvailable=true`.
- **한 번의 crash가 attempt 하나를 쓴다**(정책 `ANALYTICS_RETRY_V1`의 3회 중 1회). 다음 attempt는 Core 역할의 retry 호출이
  필요한데 Go는 poll·retry를 아직 구현하지 않았으므로 지금 Go의 Run은 `RUNNING`에 남는다.

### A28 큰 Revision의 준비

[크기 측정](NORMALIZATION_RESULT_SIZE_VERIFICATION.md)에서 가장 컸던 V2 모양을 이 저장소의 수신·발행으로 발행하고, `cmd/worker`
binary를 따로 띄워 준비를 쟀다([측정 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_size_measure_test.go),
opt-in). 각 3회다. 시간은 선점부터 `SUBMIT_READY`까지(20 ms 간격 관측), 메모리는 Worker process의 peak working set, disk는 입력
root의 파일 합계다. i5-1340P·RAM 15.6 GB의 노트북, 같은 기계의 PostgreSQL이다.

| unit × allocation | 발행 payload | 준비 시간 | process peak | ledger | manifest | disk |
|---|---:|---:|---:|---:|---:|---:|
| 1×9844 | 36.8 MB | 10.9~12.0초 | 217~300 MB | 32.8 MB | 4.7 MB | 37.5 MB |
| 2800×4 | 51.6 MB | 5.8~6.8초 | 309~390 MB | 41.0 MB | 9.9 MB | 50.9 MB |
| 4700×2 | 51.5 MB | 5.5~6.1초 | 246~326 MB | 37.6 MB | 12.0 MB | 49.6 MB |
| 137×100 | 51.7 MB | 5.6~6.2초 | 244~376 MB | 45.8 MB | 6.8 MB | 52.6 MB |

- 준비를 시작하기 전 process의 peak은 18~70 MB였다. MB는 10^6 byte다.
- 1×9844는 test를 따로 한 번 돌렸을 때 5.8초·248 MB였다. 같은 모양도 실행마다 두 배 가까이 흔들린다.
- 같은 Revision의 다른 Run은 파일을 다시 만든 뒤 같은 byte의 기존 파일을 쓴다. disk는 늘지 않았다.
- 첫 준비의 disk에는 임시 파일이 잠깐 더해지며 그 순간값은 재지 않았다.

**기본값은 확정하지 않는다.**

- `PREPARE_LEASE` 15분은 잰 준비 시간(12.0초 이하)보다 70배 이상 길다. 더 큰 Revision, 느린 disk·DB, 동시 준비는 재지 않았다.
  한 Revision은 여러 Session이 쌓여 커질 수 있어 상한이 없으므로 lease를 줄이지 않는다.
- `PREPARE_CONCURRENCY` 1을 유지한다. 준비 하나가 400 MB 가까이 쓴다. 동시 준비의 메모리는 재지 않았다.
- `MAX_INPUT_BYTES` 100 MiB는 잰 파일(최대 45.8 MB)의 두 배 이상이다. 몇 건에서 넘는지는 재지 않았다.
- Compute가 이 크기의 입력을 읽고 계산하는 시간·메모리는 재지 않았다. A26의 입력은 작은 fixture다.

## 검사

2026-12-24~25 로컬 Windows.

- 통과: gofmt(LF 기준), `go build ./...`, `go vet ./...`(Windows와 `GOOS=linux`), `internal/architecture`, 문서 링크 검사.
- `go test ./...`(PostgreSQL 연결): **한 번에 전부 통과한 실행은 없다.**
  - 첫 실행은 도중에 컴퓨터가 절전에 들어가 `bookdeletion`·`importcreate`가 시간 제한으로 끝났고 7개 package가 실패했다.
    나머지 package는 통과했다.
  - 7개 package를 하나씩 다시 돌려 `bootstrap`·`bookdeletion`·`importcreate`를 뺀 4개가 통과했다. 세 package는 끝까지 실행됐고
    연결·listener 실패가 남았다.
  - 남은 test만 다시 돌려 모두 통과했다. 가장 많이 반복한 것은 `TestAccountDeletionWorkerMainWaitsForIndependentBook`으로
    9번째에 통과했다. 확인한 실패는 Worker 시작의 `stage=listener`, `os_error_code=10014`였다. 이 기계에서 Go와 Python의 loopback
    listen·connect에 간헐적으로 나는 오류다.
- 미실행: `-race`(로컬 Windows에서 불가, CI에서 실행).
- CI의 package별 300초: 새 기본 test는 `importcreate`에 몇 초를 더한다. Compute·측정 test는 CI에서 건너뛴다.

## 확인하지 않은 것·다음 단위

- 결과 poll·grant 갱신·재시도·수신·검증·발행·ACK, 결과 조회, Core 중계, 접수의 Main 선택([후속](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)), V2 선택 활성화.
- `CREATE_HELD` 확인 절차(G3). 경보 수집·metric.
- integration의 서비스 E2E(Core → Go API → Go Worker → Compute). integration 저장소는 수정하지 않았다.
- 운영 TLS·secret·artifact host 배포, 여러 Worker instance의 Main 실행, 준비 중 종료(drain 예산보다 긴 준비의 취소)의 실제 Compute 확인.
- 디스크 부족 등 준비의 일시 실패는 상태에만 남고 log가 없다.
