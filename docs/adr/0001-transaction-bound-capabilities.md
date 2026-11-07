# ADR-0001 — Transaction-bound module capabilities

상태: **Go 구현 방향 채택(2026-11-07)**. production database API·Runner·
업무 모듈 구현·배포 완료를 뜻하지 않는다. context ADR-072의 공유 PostgreSQL 원자성을 구현하는
기술 결정이며 제품 상태·wire/hash·삭제/ACK 정책을 변경하지 않는다.

## 문제

TradingRecord/Analysis의 원자적 변경은 같은 실제 PostgreSQL Tx에 참여해야 한다. Workflow가
경계를 소유하고 참여 모듈은 자체 commit하지 않아야 한다. business contract에 pgx/SQL/공통
기술 scope를 노출하면 모듈 의존 규칙과 충돌한다. 필수 Tx를 Context에 숨기면 호출부에서
누락이 드러나지 않고 종료 후 재사용·Pool fallback 문제가 생길 수 있다.

## 결정

**Tx-bound capability를 업무 경계로 사용하고, 명시 기술 scope는 조립과 persistence adapter에만
둔다.** Context에서 Tx를 찾아 업무 의존성을 해석하는 방식을 기본으로 채택하지 않는다.

1. 공통 Runner는 Tx begin/commit/rollback과 scope 수명을 소유한다.
2. bootstrap/composition의 bridge는 callback 안에서 같은 scope로 Record와 Analysis를 binding한다.
3. module.go는 자기 내부 Store/Application을 조립하고 작은 공개 business capability를 반환한다.
4. Workflow/모듈 Application은 실제 소비하는 contract·port 또는 작은 Tx 함수를 받는다.
   root Module handle·pgx.Tx·기술 scope를 업무 인터페이스에 노출하지 않는다.
5. 일반 Command는 자기 작업의 Tx 함수를 호출한다. 교차 Workflow는 두 참여자를 같은 callback에
   받는다. 교차 참여 capability는 독립 transaction/commit 권한을 갖지 않는다.
6. 읽기 전용 pool 조회와 Tx 필수 쓰기를 구분한다. Tx 누락·종료 scope·다른 pool·중첩 호출은
   오류로 거절하고 Pool fallback/savepoint로 자동 변경하지 않는다.

명시 scope가 module root의 composition API에 나타나는 것은 허용된 기술 의존이다.
contract→platform 예외나 business DTO의 기술 타입 유출을 승인하지 않는다. 기술 Tx scope와
Record의 업무 Scope Guard는 별개다. binding은 owner/현재 generation/tombstone 검증을 대체하지 않는다. 모든 Use Case에
interface를 강제하거나 모든 모듈을 묶은 거대한 UoW를 도입하지 않는다.

## 대안과 선택 근거

| 대안 | 평가 |
|---|---|
| Context의 Tx lookup | 필수 의존이 숨겨지고 runtime 누락 검사가 필요. Context의 취소/trace 역할과 혼합되므로 기본으로 선택하지 않음 |
| 모든 business 메서드의 명시 scope | 참여가 보이지만 공통 기술 타입을 business contract에 노출. 실제 비교 실험에서 API 의존 비용 확인 |
| Tx-bound capability | business signature에서 scope를 제거, 모듈 은닉과 작은 소비자 인터페이스 유지. Tx별 binding·runtime 수명 검사의 비용을 수용 |

Context lookup 후보를 구현·성능 비교한 것은 아니다. 명시 scope와 bound capability의 같은
Runner/SQL 비교, 모듈 경계·Guard·장애/재시도 실험을 근거로 선택한다. 처리량 우위를 주장하지 않는다.
상세 binding 예시는 [14번 설계](../architecture/14-transaction-bound-composition.md)를 따른다.

## Runner 계약

- platform/database만 실제 pool/Tx 생성·해석·종료와 connection cleanup을 소유한다.
- production 기본 isolation은 READ COMMITTED로 명시 설정한다. 다른 isolation이 필요한 DB
  단위는 명시적으로 선택·검증한다. 시험의 SERIALIZABLE 설정을 모든 Command에 전파하지 않는다.
- 기술 scope는 생성 pool과 active 수명을 검증한다. 두 모듈이 같은 물리 DB의 서로 다른 Tx를
  사용하는 것은 원자성 만족이 아니다. 프로세스 내 공유 pool/같은 실제 Tx를 사용한다.
- callback은 전달받은 Context를 전파하고 같은 goroutine에서 DB 작업을 순서대로 수행한다.
  중첩 검사의 private Context marker는 Tx lookup/서비스 locator가 아니다. Background Context로
  새 Runner를 시작하는 임의 코드를 Go가 전역적으로 감지하지는 못한다.
- callback 오류·취소·panic에서 요청과 독립된 유한 cleanup Context로 rollback을 시도한다.
- 원래 오류와 cleanup driver 오류·cleanup deadline 원인을 함께 보존한다. 원래 panic 값도 전파한다.
  production 조립은 cleanup observer를 연결해야 하며, 신뢰된 observer는 신속하고 비차단이며
  panic/DB I/O를 하지 않아야 한다. payload·token·SQL 원문을 관측 정보에 노출하지 않는다.
- 실패한 connection을 정상 pool 자원으로 되돌리지 않는다. pgx의 폐기 동작을 포팅/버전 변경 시 검증한다.

Go type system은 capability 보관·scope 복사·Tx 병렬 사용을 완전히 막지 못한다. runtime 검사와
아키텍처 테스트·리뷰 규약을 함께 유지한다. production 생성자/API의 정확한 이름·option 형태는
포팅 시 확정하며 experimental Scope/WithCleanupObserver를 그대로 공개 계약으로 고정하지 않는다.

## 오류와 복구

| 실패 | 처리 |
|---|---|
| callback 오류/commit 전 취소 | rollback 시도, 원인 보존. cleanup 실패가 있으면 함께 관측 |
| ErrTxCommitRollback·constraint class 23·40001/40P01 | known-abort로 구분, 의미에 맞게 처리 |
| 40003 statement_completion_unknown | class 40에 있어도 UNKNOWN 유지 |
| commit 응답 유실 등 transport 결과 불명확 | UNKNOWN + 원인, 업무 실패/rollback으로 단정하지 않음 |
| rollback 정리 실패/timeout | 별도 cleanup 실패 + driver/cleanup Context 원인, 자동 DB 재시도 금지 |
| panic | cleanup 후 원래 panic 전파, cleanup 실패는 별도 관측 |

UNKNOWN은 원래 멱등 key·semantic fingerprint·Run/attempt identity로 권위 DB에서 상태를 복구한다.
읽기 replica나 취소된 request Context를 복구 근거로 쓰지 않는다. committed 결과가 있으면 새
Revision/Analysis를 발행하지 않고 기존 결과와 outbox 상태를 사용하며 현재 접근 Guard는 유지한다.

**새 connection의 SELECT가 0건이라는 사실만으로 rollback을 확정하지 않는다.** 이전 Tx가 아직
commit할 수 있기 때문이다. 같은 unique key/row fence·attempt 상태로 경쟁을 해소하고 영속 상태를
검증해야 한다. 확인할 수 없으면 UNKNOWN으로 남기며 새 key로 재접수하거나 발행을 반복하지 않는다.
테스트의 이전 backend PID 종료 확인은 관측 기법이며 production 복구 API 설계가 아니다.
정확한 API 오류·멱등성 보관·grant/ACK 복구는 정본 계약의 범위다.

## DB-only retry

재시도는 명시적 opt-in으로 replay-safe DB 단위에만 적용한다. SQLSTATE 40001/40P01을 처리하되
UNKNOWN·cleanup 실패·취소/deadline·소진 budget이 있으면 SQLSTATE보다 우선해 중단한다.
unique/exclusion conflict나 transport 오류를 범용 재시도하지 않는다.

시도마다 새 Tx·capability binding·Aggregate 복원과 조회/Guard/업무 판단을 다시 수행한다.
실패한 시도의 Context·scope·변경한 Aggregate를 재사용하지 않는다. 개별 SQL만 다시 실행하거나
Compute/Storage/ACK 등 외부 I/O가 포함된 전체 Use Case를 재시도하지 않는다. 외부 작업은
dispatch/outbox의 별도 수명과 멱등 계약으로 처리한다.

production은 operation deadline·최대 시도·backoff/jitter를 유한 정책으로 정의하고 소진을 관측한다.
시험의 두 번 시도/무지연·5초 cleanup 값은 운영 정책 결정이 아니다.

## 검증과 남은 조건

[기술 장애 보고서](../../engineering/TRANSACTION_RECOVERY_SPIKE.md)와 선행 보고서에서 교차
rollback·같은 Tx ID·scope 수명, 실제 TCP commit/rollback 응답 유실, cleanup deadline/panic,
실제 deadlock/serialization과 새 Tx 재시도를 검증했다.

G01의 **기술 선택**은 이 ADR로 기록하지만 production 구현 gate를 자동 완료로 표시하지 않는다.
다음 구현에서 Runner/DB executor·observer 설정·idempotency recovery를 실제 소비자와 함께
포팅하고 import 경계·원자성·환경별 TLS/proxy/장애·shutdown 검증을 실행한다.
G02의 실제 전체 SQL/Raw generation·G03/G04의 pointer/child/ACK·G05/G06의 인증/wire/migration도 남아 있다.
서비스를 별도 DB로 분리해 공유 Tx가 사라지면 context에서 원자성 대체 protocol을 먼저 결정한다.

## 결과

모듈 contract는 업무 타입만 유지하고 같은 Tx 원자성을 조립 경계에서 연결할 수 있다.
Tx별 작은 객체 생성과 binding 코드, runtime 만료 검사·복구/관측 규약의 비용이 추가된다.
이 비용을 숨기는 전역 UoW·reflection DI·암묵적 Context service lookup은 도입하지 않는다.

## 포팅 진행

[실행 기반](../architecture/16-runtime-foundation.md)에서 internal/platform/database Runner와
API/Worker 기술 조립을 구현했다. 실제 업무 module binding·멱등성 복구·production retry는 아직 없다.
기존 실험은 같은 Runner를 소비하고 synthetic commit hook은 제거했다. 40003은 순수 classifier
검사로 유지한다. [검증 기록](../../engineering/RUNTIME_FOUNDATION_VERIFICATION.md)의 실행 범위와
환경별 미검증 항목을 따른다. 이 진전이 G01 전체와 G02~G06을 자동 완료시키지는 않는다.
