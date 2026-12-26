# 분석 Worker 전체 단계·실제 Compute·크기 측정(U12)

[D14의 U12](../docs/design/analysis-worker/result-publication-and-ack.md#구현-후속-단위)다(2026-12-25). [U5](ANALYSIS_WORKER_VERIFICATION.md)의
`analysis` Worker 모드에 [U6](ANALYSIS_POLL_VERIFICATION.md)·[U7](ANALYSIS_RENEWAL_VERIFICATION.md)·[U10](ANALYSIS_RESULT_RECEIPT_VERIFICATION.md)·[U11](ANALYSIS_PUBLICATION_VERIFICATION.md)의
단계를 연결했다. 접수한 Run은 이 모드만으로 `COMPLETED`가 되고 Compute에 ACK된다.

**운영 활성화가 아니다.** 모드는 기본 꺼짐이고 켠 환경이 없다. 결과 조회(U13·U14)와 접수의 Main 선택은 없다.
계약은 Context `3106d56`, 실제 Compute는 `f7f6332`다.

## Worker

loop는 준비(`PREPARE_CONCURRENCY`), 제출(`SUBMIT_CONCURRENCY`)에 더해 poll·취소·수신·발행·ACK 각 하나와 upkeep이다. 새 단계의 동시 처리 설정은
두지 않았다. 처리량이 모자라면 instance를 늘린다. 선점·종료·ready 규칙은 U5와 같다.

접두사는 `TRADING_REVIEW_ANALYSIS_WORKER_`다. 나머지 key는 [U5](ANALYSIS_WORKER_VERIFICATION.md#worker-모드)에 있다.

| 추가 key | 기본값 | 내용 |
|---|---|---|
| `SNOWFLAKE_NODE` | **필수** | 결과 ID를 발급할 node(0~1023). `trading_review_snowflake_nodes`에 row가 미리 있어야 한다. 없으면 발행 전 staging이 실패하고 만들지 않는다([ADR-0006](../docs/adr/0006-explicit-snowflake-state-provisioning.md)) |
| `POLL_LEASE`, `POLL_INTERVAL` | 1분·5초 | poll·취소 하나의 lease(`REQUEST_TIMEOUT`의 3배 이상), 같은 job의 poll 간격 |
| `RESULT_LEASE`, `TRANSFER_TIMEOUT` | 15분·5분 | 수신 하나의 lease, payload 다운로드 기한(lease의 절반 이하) |

- `REQUEST_TIMEOUT`은 이제 30초 이하여야 한다. 발행·ACK의 lease가 1분으로 고정이고 호출 두 번을 담아야 한다.
- DB 연결은 `PREPARE_CONCURRENCY` + `SUBMIT_CONCURRENCY` + 7 이상이다. 기본값(9)은 기본 pool 10에 들어간다.
- 모드를 켜기 전에 `analysis/0011`~`0014`, `tradingrecord/0012`, U8의 삭제 Worker, U9의 조회, Snowflake node row가 있어야 한다.
- crash가 남긴 결과 spool은 정규화 Worker의 정리가 지운다. 같은 `WORKSPACE_ROOT`를 쓰므로 새 sweep을 만들지 않았다.
  정규화 Worker가 돌지 않는 배포에서는 지워지지 않는다.

`analysis_operator_required`에 code 둘을 더했다.

| code | 조건 |
|---|---|
| `poll_held` | Run이 `POLL_HELD`가 된 tick. 이후 upkeep이 `runs`(건수)와 함께 반복한다. 결과를 보류한 Run도 포함한다 |
| `acknowledgement_not_taken` | ACK를 Compute가 받지 않은 tick(한 번). 대상은 `trading_analysis_result_acks`의 `HELD`나 `last_failure_code`다 |

`compute_access_refused`·`dispatch_defect`는 새 단계에도 쓴다.

## 없는 route와 없는 job

실제 Compute는 `/trading-review/` 아래의 없는 route에도 `404 JOB_NOT_FOUND`를 준다. 그대로 믿으면 주소를 잘못 설정한 배포가 Run을 보류하고,
취소를 끝난 것으로 치고, ACK를 포기한다.

`JOB_NOT_FOUND`를 받으면 POST만 있는 경로(`…/cancellation`, ACK는 `…/acknowledgement`)에 `GET`을 한 번 보낸다. Compute는 route가 있으면
`405`를, 없으면 `404`를 준다. 이 `GET`은 아무것도 바꾸지 않는다.

| 확인 응답 | 판정 |
|---|---|
| `405` | job이 없다. 기존 규칙대로 보류·종료한다 |
| `404`·`401`·`403` | 접근 거부. backoff하고 `compute_access_refused`를 남긴다. 주소를 고치면 이어진다 |
| 그 밖·무응답 | 일시 장애. backoff한다 |

실제 Compute process에서 이 응답들을 확인했다. **route는 맞지만 다른 DB를 쓰는 Compute에 연결한 경우는 구분하지 못한다.** 그때의 Run은 보류되며 푸는
절차는 C7이다.

## 수용 기준

| ID | 결과 | 근거 |
|---|---|---|
| ARP-A11 | 통과(로컬 process) | 아래. integration의 서비스 E2E는 미실행 |
| ARP-A12 | 측정함 | [큰 결과](#arp-a12-큰-결과) |
| APG-A12 | 통과(로컬 process) | 아래 |

### ARP-A11·APG-A12 실제 Compute

[test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_compute_test.go)가 Compute의 API·worker process, 이 저장소의 API Main(입력 grant)과
Worker Main을 test CA의 TLS로 잇는다. 접수 뒤의 진행은 모두 Worker Main이 한다. CI는 Compute가 없어 건너뛴다.

- **완료.** 접수한 Run이 `COMPLETED`, 결과 `PUBLISHED`, ACK `ACKED`가 됐다. payload 14,093 byte, metric 3, membership 3, unit 1이다. ACK 뒤 Compute의
  payload 조회는 `404 PAYLOAD_NOT_FOUND`다.
- **crash 뒤 재시도.** Compute worker를 두 입력을 받은 직후 죽였다. 60초 lease 뒤 새 worker가 소비된 grant로 실패했고, Go가 새 grant 2개로 두 번째
  attempt를 시작해 완료했다. crash부터 ACK까지 1분 5초다.
- **삭제.** 두 `COMPLETED` Run이 있는 Book을 삭제 Worker로 지웠다. 결과·chunk·ACK row와 입력 파일이 없고 Compute의 job 조회는 `404`다.

처음에는 분석 기간에 거래가 없어 결과의 membership·unit이 0건이었다. 기간을 고치고 0건이면 실패하게 했다.

### Worker Main

[test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_pipeline_test.go)는 test용 TLS Compute로 다음을 확인했다.

- 실패한 attempt 뒤의 두 번째 attempt가 발행·ACK되고 최신 분석 포인터가 옮겨진다. ready는 `200`이다.
- route가 없는 동안 Run은 그대로 기다리고, 돌아오면 완료된다. poll·grant 갱신·취소·descriptor·ACK를 각각 확인했다.
- Compute가 job을 잃으면 `poll_held`를 바로, 이후 건수와 함께 남긴다. 닫힌 Run의 job은 취소된다.
- 다운로드 중 종료하면 그 수신을 끝내 봉인하고 새 일을 잡지 않는다. 다음 Worker는 Compute에 다시 묻지 않고 발행한다.
- credential·grant·job ID·payload ID는 log에 없다.

### ARP-A12 큰 결과

[크기 측정](NORMALIZATION_RESULT_SIZE_VERIFICATION.md)에서 가장 컸던 V2 모양의 Revision을 실제 Compute가 분석한 결과다
([측정 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_measure_test.go), opt-in, 각 3회). 준비·제출한 Worker를 끄고 Compute가
끝난 뒤 새 `cmd/worker` process를 띄워, 결과 처리만의 시간과 peak working set을 쟀다. "수신"은 `RESULT_READY`부터 `SEALED`까지로
descriptor·다운로드·검증·저장을 모두 담는다. 준비 측정과 같은 노트북이다. MB는 10^6 byte다.

| unit × allocation | payload | membership | Compute 계산 | 수신 | 발행 Tx | process peak | DB 증가 | 수신 WAL |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 1×9844 | 13.6 MB | 3 | 4초 | 1.3~1.5초 | 23~34 ms | 95~111 MB | 13 MB | 13~14 MB |
| 2800×4 | 27.2 MB | 8,400 | 64~83초 | 8.6~11.8초 | 33~50 ms | 173~180 MB | 32 MB | 34 MB |
| 4700×2 | 32.7 MB | 14,100 | 35~37초 | 3.0~3.2초 | 11~34 ms | 194~200 MB | 40 MB | 44 MB |
| 137×100 | 19.6 MB | 411 | 6초 | 1.8~2.2초 | 17~28 ms | 124~136 MB | 19 MB | 20 MB |

- 발행 Tx의 WAL은 8 KB 이하, ACK는 발행 뒤 0.06~0.22초다. 결과 처리 전 process의 peak은 약 22 MB다.
- 4700×2의 결과 3건(row 56,511개) 삭제는 171 ms다. 한 Tx에서 지우고 되돌려 쟀다. 결과 3건이 있는 Book 전체의 삭제는 10초~2분 17초인데,
  137×100을 1초 간격으로 표본했을 때 대부분이 기존 `trading_ledger_revision_records` 삭제였고 결과 삭제는 잡히지 않았다.
- 2800×4가 더 큰 4700×2보다 오래 걸린 이유는 밝히지 않았다.
- PostgreSQL은 `fsync=off`인 같은 기계의 test cluster이고 Compute와는 loopback이다. **실제 disk·network에서는 더 느리다.**

기본값은 바꾸지 않는다.

| 기본값 | 판단 |
|---|---|
| `RESULT_LEASE` 15분, `TRANSFER_TIMEOUT` 5분 | 잰 수신(11.8초 이하)보다 훨씬 길다. 상한 100 MiB도 약 0.35 MB/s면 5분 안에 받는다 |
| 발행·ACK lease 1분 | 발행 Tx는 결과 크기와 거의 무관하게 50 ms 이하다 |
| `MAX_PAYLOAD_BYTES` 100 MiB | 잰 가장 큰 결과의 약 3배다. 넘으면 Compute가 `RESULT_PAYLOAD_TOO_LARGE`로 끝낸다. (후속: 이 측정에는 손실이 거의 없었다. 손실이 잦으면 [거래 900개에서 넘는다](../docs/design/analysis-worker/metric-response-size.md#c9로-풀리지-않는-문제-결과-자체의-크기)) |
| 수신 loop 하나 | 하나가 최대 200 MB를 쓴다. 한 process에서 준비(최대 390 MB, [A28](ANALYSIS_WORKER_VERIFICATION.md#a28-큰-revision의-준비))와 겹칠 수 있고 **겹친 peak은 재지 않았다** |

상한(100 MiB)에 가까운 결과와 동시 수신은 재지 않았다.

## 실행

2026-12-25, Windows 11, Go 1.27.4, Python은 Compute checkout의 `.venv`, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55483`,
`refinvest_integration`)다. 기존 DB는 쓰지 않았고 Compute checkout은 읽기만 했다.

| 검사 | 결과 |
|---|---|
| `gofmt`, `go vet ./...`, `go build ./...`, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 581개(test마다 process 하나, 동시 4개) | 통과 570, 실패 0, 건너뜀 11 |
| 나머지 package 68개 | 통과 |
| 실제 Compute test, 크기 측정(환경 변수를 준 별도 실행) | 통과 |

- 건너뛴 11개는 크기 측정, 실제 Compute 실행, 다른 test가 부르는 보조 process다.
- 새 규칙에 결함 9가지를 넣어 모두 test가 잡는지 확인했다(route 확인 다섯 곳, 발행·ACK·취소 loop의 누락, 보류 건수 경보).
- 이 PC는 `127.0.0.1` bind가 몇 분씩 계속 실패할 때가 있다(WinError 10014, 시도의 약 3분의 1). `::1`은 실패하지 않았다. 그래서 저장소 밖
  `go build -overlay`로 test listener와 `httptest`의 주소만 `::1`로 바꾸고 socket 생성을 재시도하게 했다. 저장소의 test는 `127.0.0.1`을 쓴다.
- 미실행: `go test -race`, Linux(CI).

## 하지 않은 것

- 결과 조회 operation(U13·U14), 접수·조회의 Main 선택([후속](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)), Core 중계, V2 선택 활성화.
- integration의 서비스 E2E와 그 migration 목록. integration 저장소는 수정하지 않았다.
- `CREATE_HELD`·`POLL_HELD`·ACK `HELD`를 끝내는 운영 절차(C7, D9 G3), 경보 수집·metric.
- 기존 DB migration, Snowflake node의 운영 등록, 운영 역할·TLS·secret.
- 여러 Worker instance를 실제 Compute와 함께 돌리는 확인.
