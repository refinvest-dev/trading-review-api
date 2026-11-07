# 실행 수명·Compute·ACK

## 시간의 종류
| 경계 | 만료 의미 |
|---|---|
| 브라우저/Core/Go HTTP | 응답 대기 종료, 작업 실패 확정 아님 |
| Compute 제출/poll/취소 HTTP | 해당 통신 결과 불명확 가능 |
| Attempt deadline | 실행 시도 정책에 따른 종료 |
| 전체 Run deadline | 대기/재시도를 포함한 작업 수명 |
| Worker lease | 처리 소유권 인계 가능, 계산 실패와 다름 |

조회/접수/업로드/다운로드는 별도 시간·크기 예산을 갖는다. 숫자는 측정과 기존 계약 대조 후 정한다.
정책이 지원하는 deadline은 영속화하고 재시도/재시작으로 임의 연장하지 않는다.
새 hard-deadline 정책/오류 enum은 ADR-071 승인 전 도입하지 않는다.

## 접수와 작업 분리
검증 → Run/Dispatch/멱등성 저장 → Commit → 계약에 따른 비동기 응답과 Run ID.
Worker가 lease 선점 → Tx 종료 → Compute 제출/poll → 결과 검증/staging → 짧은 발행 Tx.
HTTP handler에서 request context를 떼어 background goroutine으로 실행하는 방식은 금지한다.
API와 Worker는 각각 lifecycle/shutdown을 가진 프로세스이고 같은 application 규칙을 사용한다.
종료 시 새 claim을 멈추고 제한된 drain 후 lease/checkpoint로 재개한다. 배포 시 lease owner/attempt
fencing을 유지해 오래된 Worker가 새 결과를 덮어쓰지 못하게 한다.

Compute 결과는 count/size/hash/version/pin/lineage/evidence를 독립 검증한다.
큰 결과는 protected spool/stream과 bounded batch로 처리한다. transport integrity 검증 전
parse/staging 금지 등 기존 result delivery 순서를 보존한다. object I/O는 Tx 밖에서 한다.
비공개 staging 작성도 삭제 Guard/generation을 검증하며 idempotent cleanup을 갖는다.

## 취소
브라우저 연결 종료는 요청 처리 취소다. 접수 Commit 뒤 Run은 계속된다.
Commit 여부를 못 받은 클라이언트는 같은 멱등성 키로 확인한다.
명시적 취소 Command는 소유권/상태 확인 → 취소 의도 영속화 → 후속 발행 차단 → Compute 취소
→ 실제 종료 확인/정리로 진행한다. 중간 상태/endpoint/오류는 기존 state machine과 wire에 맞춰 확정한다.
취소 접수, 계산 중단, purge 완료는 다른 상태다. 발행과 취소는 같은 guard/CAS로 승자를 결정한다.
발행이 먼저면 기존 결과를 유지하고 이미 완료를 반환한다. 취소가 먼저면 늦은 결과 공개를 막는다.
취소가 기존 Revision 삭제를 의미하지 않는다. 복합 재처리 취소 시 R1/A1을 유지한다.

## ACK
각 모듈의 결과 disposition과 ACK outbox는 같은 Tx에 저장하고 commit 후 전송한다.
ackId/run/attempt/payload hash/generation/disposition은 재전송에서 동일하다.
전송 성공 직후 crash는 동일 ACK 재전송으로 복구하며 결과를 재발행하지 않는다.
PERSISTED/DISCARDED_STALE 등 정확한 enum/조건은 기존 Compute 계약을 따른다.
취소용 disposition을 임의로 추가하거나 모든 취소를 stale generation으로 위장하지 않는다.
보존 만료/독성 메시지/재시도 exhaustion은 관측·운영 복구 대상으로 명시한다.

## 자원·동시성과 ACK 복구 재검토

goroutine의 생성·join·오류 전달과 stream/rows/file의 Close·크기 제한은 [Go 설계](11-go-design.md)를
따른다. lease heartbeat 중단과 작업 goroutine 종료를 확인하고 pool을 닫는다. request Context와
Tx/버퍼를 Worker로 넘기지 않는다. 제한된 worker pool/backpressure와 stale attempt fencing을 함께 적용한다.

일반 발행과 복합 재처리 staging을 구분한다. 현행 계약상 staging만 완료한 시점의
조기 PERSISTED는 금지다. 최종 발행을 기다리는 동안의 ACK/terminal receipt TTL 복구는
아래 3단계 확인 항목의 후속 계약 gate로 남긴다.
ACK 전달 보장은 재시도·보존·관측 정책과 결합하며 무제한 exactly-once 보장으로 표현하지 않는다.

현재 Normalization 결과 수신은 정본대로 transparent decompression을 끄고 Content-Encoding을
body 수신 전에 검증한다. 범용 transport 기본값이 이 정책을 우회하지 않도록 adapter가 명시한다.

## 3단계 ACK 계약 확인

context TRADING_REVIEW_PERSISTENCE §7.1과 TRADING_ANALYTICS_JOB_PROTOCOL은 검증된 결과의
publication commit 이후 PERSISTED ACK를 허용한다. 따라서 비공개 R2/A2 staging만 완료한 시점의
조기 PERSISTED는 현재 계약으로 금지한다. 새로운 disposition을 발명하지 않는다.
일반 발행 ACK는 확정 outbox를 동일 identity로 재전송한다.

복합 재처리에서 R2가 A2를 기다리는 동안 terminal/receipt TTL이 만료될 수 있다. 준비 결과의
durable local 보존과 ACK 전달 가능성은 별개다. 현재 정본에는 이 경로의 늦은 ACK 완료/만료
receipt 복구 절차가 충분히 정의되어 있지 않으므로 재처리 runtime 구현 전 context 계약 gate로 둔다.
단순히 payload를 다시 계산하거나 대기 시간을 임의로 늘리는 해결책을 사용하지 않는다.

## 삭제 후 수행 가능한 제어 작업

Guard가 차단하는 정상 admission/retry/publication/query/grant와 삭제·cleanup·ACK 제어 경로를
구분한다. Worker의 모든 동작에 ACTIVE Book 검사를 일괄 적용하면 삭제 후 purge/ACK도
영구 중단될 수 있다. 제어 경로는 서비스 인증과 자신의 request/outbox/checkpoint·owner·scope·
lease 권한을 검증하고, 차단 상태에서도 필요한 최소 작업만 수행한다. 정상 읽기/발행 권한을
되살리는 우회 API는 제공하지 않는다.

publication Tx에서 PERSISTED로 확정된 outbox는 이후 삭제가 발생해도 재전송 중 disposition을
DISCARDED_STALE로 변경하지 않는다. stale discard는 별도의 실제 검증 결정이며 동일 ACK를
덮어쓰는 수단이 아니다. 기존 V5 ACK table이 Run/Session FK 없이 purge 후에도 남도록 한 의도를
보존한다. 삭제 뒤 endpoint의 부재/거절/만료는 정본 receipt/purge 규칙으로 분류하며 임의 ACK
성공 처리나 신규 ACK 발명을 하지 않는다. 정확한 만료 복구는 열린 계약 gate다.

## ACK 정책 초안 진행

context ADR-073에서 제한된 발행 판단 창과 custody protocol 대안을 검토 중이다.
채택 전에는 기존 계약을 적용하며 G04는 열린 상태다. [소스 대조와 후속 검증](../../engineering/REPROCESSING_ACK_REVIEW.md)을 참조한다.

## claim과 입력 Guard의 후속 증거

[입력·queue Guard](15-input-queue-guards.md)는 짧은 queue claim Tx를 commit한 뒤 업무 Tx에서
현재 parent/입력 가용성·lease owner/attempt/expiry를 검사하는 후보를 구체화한다.
[실험](../../engineering/INPUT_QUEUE_SPIKE.md)은 외부 Compute 없이 결과 반영 경계를 검증했다.
제출 전 승인·삭제 tombstone·취소/ABSENT·ACK/외부 purge의 기존 계약은 별도로 구현해야 한다.
