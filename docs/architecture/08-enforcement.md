# 검증과 구현 gate

이 문서는 검증 요구사항과 단계별 구축 이력이다. 현재 CI는 build/vet/필수 PostgreSQL/race를 실행하며
전체 업무/서비스 E2E·snippet drift 검사를 모두 구축한 것은 아니다. [현재 구현 상태](../../engineering/IMPLEMENTATION_STATUS.md)와
[26번 테스트 기준](26-test-reference-docs.md)을 우선 진입점으로 읽고 각 보고서의 실제 범위를 확인한다.

## 정적 검사
go list 기반 import graph로 production/test 각각 허용 규칙을 검사한다.
중첩 internal compiler 검사 외에 domain→I/O, application→adapter, Record→Analysis,
platform→업무모듈, contract→중첩 internal, bootstrap→중첩 internal을 금지한다.
go.mod/toolchain 확정 후 format/vet/unit을 CI에 연결하고 지원 환경에서 race 검사를 실행한다.
금지 import의 음성 fixture로 검사가 실제 실패하는지 확인한다. 테스트 예외가 production 우회를
허용하지 않게 scope를 분리한다. 문서 링크와 context snapshot 검사도 CI 대상이다.

## 필수 시나리오
| 범위 | 증거 |
|---|---|
| Tx | 누락/중첩/종료 scope/오류/취소/panic/교차 rollback/commit 불명확성 |
| 권한 | 타 사용자 ID, 잘못된 부모 관계, 위임 audience/서명/만료/서비스 불일치 |
| 동시성 | 삭제 대 발행, 요청 count 대 신규 write, 동일 접수 중복 |
| 재처리 | A2 실패/취소, 최종 Tx 실패, staging 비노출, R1/A1 유지 |
| 결과 | V1/V2 pin·golden bytes/hash·큰 숫자/decimal·크기 초과·불완전 stream |
| ACK | commit 후 전송 실패, 전송 성공 직후 crash, 동일 ACK replay |
| lifecycle | Raw-only 보존, 실제 purge 검증, Worker restart/lease fencing |
| 취소 | 접수 응답 유실, 브라우저 abort, 명시 취소 대 완료 경합 |

DB 원자성/잠금 테스트는 실제 PostgreSQL로 실행하고 mock만으로 통과시키지 않는다.
Context Acceptance Scenario ID에 매핑하며 아직 대응 ID가 없으면 정본에서 먼저 정의한다.
Go golden tests는 Context vector를 소비하며 기대값을 Go 구현으로 재생성하지 않는다.
E2E는 integration 계약 동기화 성공 후 실행한다. 기존 Strategy/Backtest 회귀는 유지한다.

## 2단계에서 추가한 검사 범위

[의존 규칙 표](10-dependency-rules.md)를 production/test import graph의 기준으로 사용한다.
workflow root를 포함한 composition 경계, application의 직접 contract 주입 허용,
contract→platform/내부 타입 금지, adapter→application 구현 금지를 검사한다.
공개 constructor signature에 접근 불가능한 internal 타입이 노출되지 않는지 최소 외부 소비자
컴파일 fixture로 검증한다. route 중복과 API 생성 시 Worker 미시작도 composition 테스트로 확인한다.
모듈 내부 테스트는 그 내부에, 교차 Tx 검증은 실제 공개 capability를 사용하는 서비스 수준에 둔다.
테스트 편의를 위해 production contract를 넓히지 않는다.

## Go 재검토로 추가한 검증

- 동일 module 안 외부 package 소비 fixture로 공개 API와 중첩 internal 은닉을 컴파일 검증한다.
  repo 밖 소비 fixture는 root internal 때문에 차단되므로 모듈 간 공개성 검증을 대신할 수 없다.
- go vet copylocks 등 기본 검사, zero value·복원 불변식, slice/map copy ownership을 확인한다.
- typed nil 의존성 유입, 취소 후 goroutine 종료·join, stream 중도 실패의 Close/cleanup을 확인한다.
- race 검사 성공만으로 DB 동시성/업무 원자성을 증명하지 않는다. 실제 PostgreSQL 경합 검증을 유지한다.
- contract에는 DTO/오류 외 필요한 작은 인터페이스만 두며 함수 주입과 소비자 인터페이스도 검사에서 허용한다.
- 재처리 staging ACK 시점과 TTL 복구는 계약 확정 후 테스트를 추가한다. 현재 성공을 주장하지 않는다.

## 1~3단계 리뷰 회귀 시나리오

- Book 차단 뒤에도 권한 있는 purge/ACK 제어 작업은 진행하고 정상 query/admission은 거절.
- 공개 Commit 후 삭제·ACK 재시도 경합에서 원 disposition/identity 유지, 실패/부재를 임의 성공 처리하지 않음.
- 분석만 재처리할 때 새 Revision 없음, 복합 재처리 실패/취소 시 R1/A1 유지.
- 기존 ACCEPTED Session을 변경하지 않는 재처리 준비·최종 공개, 일반 retry와 child identity 분리.
- bounded Revision reader의 page 간 pin/순서 유지, 삭제 중 접근 거절, reader 자원 정리.
- 같은 key 재전송 사이 registry/default/token/trace가 달라져도 기존 admission pin과 결과 유지.
- Tx-bound capability 종료 후 호출·rollback 실패·commit 결과 불명확성 분류.
- 공유 DB restore 계획이 다른 서비스 데이터를 침범하지 않는지 이관 리허설에서 확인.

이 목록은 추가할 검증 명세이며 이번 문서 리뷰에서 실행한 runtime 테스트가 아니다.

## 모듈·Guard fixture의 구축 범위

[후속 실험](../../engineering/SCOPE_GUARD_SPIKE.md)에 한해 모듈 root의 공개 조립 소비, 다른
모듈 nested internal import의 실제 거절, Workflow/Application/Port/Contract의 기술 의존 검사를
추가했다. PostgreSQL 대기를 관측한 삭제 대 발행·부분 purge와 count/checklist rollback도 검사한다.
production 전체 import graph·음성 fixture 범위와 서비스 E2E가 완료됐다는 뜻은 아니다.

## 입력·queue fixture의 구축 범위

[확장 실험](../../engineering/INPUT_QUEUE_SPIKE.md)에 한해 Session/Artifact parent·TTL·잠금
순서·불변 pin, active-run 접수 원자성, SKIP LOCKED claim, claim commit 뒤 재진입, lease
owner/attempt/DB-clock fencing, 하위 inventory 생성 경합·rollback을 검사했다. 실제 Compute
제출·ACK·정본 source generation 표현·전체 production 검사와 E2E는 완료로 표시하지 않는다.

## Tx 장애·DB retry 구축 범위

[장애 보고서](../../engineering/TRANSACTION_RECOVERY_SPIKE.md)는 실제 loopback transport fault,
cleanup deadline/panic·connection 폐기, 실제 deadlock/serialization의 새 Tx 재시도를 검사한다.
40003은 별도 classification seam이며 자연 발생 server 오류 실험이 아니다. [ADR-0001](../adr/0001-transaction-bound-capabilities.md)의
production 포팅에서는 observer 설정·권위 DB idempotency recovery·환경별 TLS/proxy·실제
아키텍처/원자성 검사를 다시 실행한다. 모든 서버 장애·서비스 E2E 완료를 주장하지 않는다.

## 현재 runtime 검증

[실행 기반 검증](../../engineering/RUNTIME_FOUNDATION_VERIFICATION.md)에 production Runner를 소비하는
기존 DB fixture, cmd build, config/로그 비노출, 실제 HTTP probe/drain/join과 직접 import 검사를 추가했다.
Windows 로컬 실패를 전체 통과로 처리하지 않으며 Linux CI와 구분한다. 실제 업무 binding·전체
production SQL/Guard·환경별 복구·인증/wire·migration/E2E는 남아 있다.

## 실제 Account/Book 모듈 검증

[조회 검증](../../engineering/ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md)은 새 production 모듈의
owner/parent/tombstone·bigint 보존·삭제 전후 snapshot·scope 수명·isolation을 확인한다. 직접 import
검사에 domain의 비-domain 의존, contract의 구현/SDK 의존, 업무 코드의 module root 접근을 추가했다.
새 production tradingrecord/internal import가 실제 Go 도구에서 거절되는 negative fixture도 검사한다.
testdata는 production source walk에서 제외하고 해당 fixture를 별도로 명시 실행한다. 모든 build-tag나
간접 import graph/미구현 업무·인증/E2E 완료를 뜻하지 않는다.
