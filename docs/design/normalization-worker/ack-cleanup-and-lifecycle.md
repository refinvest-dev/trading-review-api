# ACK·정리·삭제·프로세스 수명 실행 카드

상태: [Worker 검토안](README.md)의 W08~W10. runtime/운영 활성화나 실제 삭제·복구 완료 기록이 아니다.

## W08 — ACK Dispatcher

1. 결과 disposition과 같은 Tx로 commit된 outbox만 claim한다. 미commit 결과나 검증 중 stage에 PERSISTED를 보내지 않는다.
2. 짧은 claim Tx에서 ACK 전용 nonce/version·counter를 기록하고 commit한다.
3. DB Tx 밖에서 저장된 **동일 ACK**를 보낸다. ackId/key·Run/job/payload·최종 attempt·hash/generation·disposition·장기 result ID를 재생성하지 않는다.
4. 새 Tx의 현재 ACK claim/CAS로 accepted·retry·safe terminal 실패를 기록한다. 전송 직후 crash면 같은 ACK로 다시 보낸다.
5. ACK 실패는 publication을 취소하거나 Revision/Session 전이를 재실행하는 이유가 아니다.

deadline은 Core source처럼 payloadExpiresAt과 ACK occurredAt+pin된 retry elapsed 중 이른 값 등을 대조해 확정한다.
Run elapsed·result 수신 counter를 ACK counter로 재사용하지 않는다. expiry/예산 소진·정본 rejected는 운영 복구 상태이며
성공 전송으로 표시하지 않는다. payload가 이미 없다는 이유만으로 accepted ACK를 추정하지 않는다.
retry는 nextDue를 영속화한다. process sleep/restart로 backoff/expiry를 새로 시작하지 않는다.
outbox key가 같아도 full binding이 다르면 conflict이며 DO NOTHING으로 조용히 승인하지 않는다.

ACK 제어는 정상 사용자 data 조회와 다르다. Session/Book 차단 뒤 필요한 기존 disposition/receipt를 정본 보관 규칙 안에서 유지한다.
삭제 control이 허용된다고 모든 publication/사용자 조회가 재개되는 것은 아니다. 삭제와 outbox cleanup이 동시 실행될 때
남은 payload/Compute 자원·checkpoint를 잃지 않도록 전체 lock/checklist 계약으로 검증한다.
Analysis ACK outbox는 Analysis 소유다. 공통 HTTP transport만 공유하고 business outbox를 platform에 합치지 않는다.

## W09 — Cleanup와 Runtime Deletion

| 자원/단계 | 해야 할 일 | 완료로 볼 수 없는 것 |
|---|---|---|
| 수신 spool/부분 stage | Session/Run/attempt·generation·자원 owner/lease로 취소·Close/join·정리·orphan 복구 | 단순 파일 나이/DB row 미조회 |
| 미채택 upload/독립 copy | adoption/UNKNOWN·참조·active workspace/lease·grace를 해소한 뒤 실제 purge | DB rollback·expired claim만으로 즉시 삭제 |
| Compute 정상 취소 | 같은 job의 실행 중단 요청/현재 상태 확인 | CANCELLED만으로 전체 runtime 부재 |
| Compute 삭제 | Run/Session/source generation와 request/scope generation의 고정 identity로 tombstone·actual absence 요청 | 404·TTL·cancel 수용·lease 만료 |
| DB/Object/DEK purge | 고정 checklist의 현재 lease/version 아래 외부 I/O 후 CAS·부재 proof 기록 | locator/DEK column NULL 또는 count 0만 확인 |
| 상위 완료 | 필수 component의 현재 scope/generation 부재 증거·remediation 관계 검증 | 일부 purge·과거 terminal row만 근거 |

Runtime deletion은 `PUT /trading-review/normalization-runs/{coreNormalizationRunId}/deletion`을 사용한다.
create 응답 유실로 jobId가 없어도 원 Run identity로 요청한다. sourceDeletionGeneration과 삭제 request의 scope generation은
서로 다른 의미이며 숫자 대소로 비교하거나 source pin을 현재값으로 바꾸지 않는다.
Compute 응답의 Run/Session/source generation/request ID/scope generation을 모두 확인하고 현재 cleanup claim/CAS로 checkpoint를 저장한다.
PENDING은 정상 비동기 대기이며 dependency 실패 횟수를 늘리지 않는다. 실제 오류에만 versioned bounded backoff·정본 SLA를 적용한다.
stale/foreign 응답은 checkpoint·pointer/capacity를 변경하지 않는다. 원격/legacy 실행 자원의 부재를 확인할 수 없으면 미완료다.

Raw-only는 raw/관련 normalization을 차단하며 기존 Ledger/Analysis·새 분석에 필요한 보존 입력을 지우지 않는다.
Session/상위 삭제는 해당 closure/Analysis·재처리까지 Workflow가 같은 Guard·원자 접수와 checklist로 조율한다.
서버 종료/브라우저 abort를 사용자 취소·삭제 command로 변환하지 않는다. 이 설계에서 새 public cancel endpoint를 만들지 않는다.

spool은 보호된 암호화 workspace·opaque 이름·제한 quota·명시 owner/생성시각·최소 권한 아래 두고 backup에서 제외한다.
정상/예외/삭제 경로와 crash sweeper를 모두 둔다. sweeper가 살아 있는 수신 작업의 파일을 나이만으로 지우지 않도록 resource lease와 결속한다.
Core legacy [Spool](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/compute/src/main/kotlin/com/refinvest/core/tradingreview/adapter/compute/NormalizationResultSpool.kt)은 ciphertext와 process-memory key, 별도 경로/나이 기반 정리를 사용한다.
이를 Go 자원별 삭제/checkpoint/실제 부재 증명으로 그대로 확대하지 않는다.

## W10 — Host 종료·재시작·관측

Go [실행 기반](../../architecture/16-runtime-foundation.md)의 종료 순서에 Worker 작업을 연결한다.

```text
signal -> 신규 tick/claim 중단 -> bounded in-flight drain
       -> 기한 뒤 operation/stream 취소 -> goroutine/reader/heartbeat join
       -> 정당한 lease/checkpoint 정리 -> pool Close
```

진행 중 submit 취소는 remote create 취소가 아니다. send 여부가 불명확하면 원 intent/key를 보존해 UNKNOWN 복구 대상으로 남긴다.
결과 stream 취소는 stage/payload를 publish하지 않으며 현재 lease 아래 partial checkpoint/cleanup만 남긴다.
확정 publication 뒤 process 중단은 ACK 재전송으로 복구한다. ACK 외부 성공/로컬 CAS 전 중단도 동일하다.
drain context와 durable business deadline을 섞지 않는다. 취소된 operation ctx로 rollback/cleanup·복구를 실행하지 않고
독립된 **유한** cleanup 수명을 사용한다. 처리하지 못한 일은 영속 checkpoint에 남기며 무기한 Background goroutine으로 숨기지 않는다.
join 실패 시 DB pool을 먼저 닫지 않는다. 기존 ErrUndrained/fatal 경계를 유지하고 실제 Worker 결합은 별도 검증한다.

재시작은 due/lease·create UNKNOWN·미완료 grant update·지원 stage checkpoint·ACK/cleanup 의도에서 복구한다.
Core TR writer/Worker는 중단하고 Go만 TR 쓰기를 소유한다. 두 writer를 동시에 실행하는 migration 모드를 요구하지 않는다.
기존 Core 인증/중계의 존속과 TR 쓰기 중단을 구분한다. transition pause는 claim뿐 아니라 send 중인 작업/UNKNOWN·publication의
drain과 인계 자료까지 포함한다. Core session advisory send fence의 connection 수명을 Go application에 그대로 노출하지 않는다.

관측은 bounded step/status/safeCode·duration·queue lag·retry/UNKNOWN 수·lease loss·spool pressure·ACK backlog·purge PENDING을 사용한다.
opaque ID/trace는 허용된 log/audit 필드에만 두고 metric label에는 넣지 않는다. 원 payload/filename·Object path·signed URL·
credential/DEK·거래값은 log/error/trace/backup으로 내보내지 않는다. panics/driver/parser 원문도 safe boundary를 거친다.

근거: [ACK service](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingNormalizationAcknowledgementService.kt)·[ACK store](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[Transition fence](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationTransitionGate.kt)·
[Compute deletion](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/normalization_deletion.py)·[Runtime Deletion](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_RUNTIME_DELETION.md)·
[Lifecycle observability](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_DATA_LIFECYCLE.md#10-logging과-observability).
