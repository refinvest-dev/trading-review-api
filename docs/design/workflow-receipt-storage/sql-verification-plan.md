# receipt 격리 SQL 검증 계획

상태: **실행 범위 제안·미구현/미실행**, 2026-11-16. [물리 후보](physical-model.md)·[SQL/잠금](sql-and-lock-plan.md)을 검증할 좁은 기술 계획이다.
업무 Store/Use Case/HTTP/Worker·운영 migration·실제 source/Compute/Storage를 구현/호출하는 계획이 아니다.
[ADR-082 신규 입력 정책](../workflow-request-profile.md)은 채택됐다. 정확 wire/consumer·실제 적용과 분리해 기술 실험을 설계할 수 있으나, 이번 정책 문서 작업을 SQL 실행 승인으로 확대하지 않는다.

## 실험 소유권과 환경

후속 구현 위치 후보는 Go의 별도 `experiments/receiptstorage/`다. 실제 소비가 생기기 전에 module contract/production adapter를 채워 넣지 않는다.
runtime이 experiments/testsupport를 import하지 않는 기존 규칙을 유지한다. 기술 실험용 relation/작업 marker는 업무 Aggregate/새 Workflow engine이 아니다.
기존 [격리 DB helper](../../../internal/testsupport/postgres/database.go)·[ADR-0001](../../adr/0001-transaction-bound-capabilities.md)의 실제 Runner/Scope 수명·동일 pool 규칙을 사용한다.
helper는 loopback `refinvest_integration`·검증한 실제 DB·자기 disposable schema만 허용한다. 이 문서 작성 중 DB 연결/환경 값 조회·DDL 실행은 하지 않았다.
각 test의 Context/connection/채널 대기는 유한하고 t.Cleanup으로 자기 schema만 정리한다. 임의 개발/운영 DB·shared public schema·Flyway baseline/repair는 대상이 아니다.

## fixture와 능력 경계

profile/slot/lookup/ledger/binding·최소 작업 marker를 disposable schema에 한정해 구성한다. source/owner/Guard·claim/control은 명시 synthetic fixture이며 실제 권위 검증 지원을 주장하지 않는다.
원 key/lookup tag는 synthetic 값이고 실제 HMAC/암호화/KMS 보안 실험이 아니다. 새로운 public hash·실제 key/descriptor/거래 자료를 넣지 않는다.
동시 정상 경로는 같은 Pool에서 독립 connection/Tx를 사용한다. 다른 Pool은 bound capability의 foreign-pool 거절을 확인하는 음성 사례에만 사용한다.
행/connection의 도달 지점은 채널 barrier·조건부 lock 관측으로 동기화한다. 임의 sleep/응답 소요 시간만으로 잠금 순서를 입증하지 않는다.

## 먼저 검증할 기술 사례

| 사례 | 제어/관측 | 기대 assertion |
|---|---|---|
| 빈 key 두 동시 admission | 같은 profile/namespace advisory key를 두 Tx가 요청. 첫 Tx의 의도된 barrier 뒤 두 번째 try-lock/진입 관측 | 첫 commit 뒤 두 번째가 원 slot을 읽고 새 중복 slot/ledger가 없음 |
| namespace 충돌 대조 | 다른 synthetic tag지만 같은 축약 advisory64 key | 직렬화만 추가. full unique/capsule 역할 대조에서 다른 identity를 Replay로 합치지 않음 |
| profile SHARE/회전 | reader mutation이 SHARE를 보유한 동안 정비 UPDATE를 시도. KEY SHARE 대조는 별도 | SHARE 보유 중 metadata 변경 불가, 종료 후 가능. KEY SHARE를 대용으로 삼을 수 없음을 확인 |
| stale crypto epoch | 옛 expected epoch를 가진 작업을 현재 profile 변경 뒤 실행 | namespace mutation 전에 stale 검출. 새 slot/lookup 삽입 없음 |
| owner/op 복합 FK·부모 삭제 | 다른 owner/op lookup 삽입·자식이 남은 slot 삭제 시도 | 제약 거절·전체 rollback. fixture Member/Book 부재와 control carrier 생존을 구분 |
| 전환 원자성 | ledger 제거/slot CAS/work marker 사이에 오류·취소/panic 주입 | 전부 rollback·예약 유지. CAS0도 앞선 DML을 commit하지 않음 |
| 해제/재접수 ABA | 옛 incarnation 제거 후 동일 namespace에 새 incarnation. 옛 worker의 expected version도 우연히 같게 준비 | 옛 incarnation CAS는 새 예약을 바꾸지 못함. missing을 자동 신규 claim으로 처리하지 않음 |
| control/clock 조건 | synthetic pending/FAILED·anchor 미정·변경 revision과 post-lock 판단 fixture | 잘못된 eligibility에 release 불가. 실제 삭제/180일 정책 전체 검증이라고 주장하지 않음 |
| bounded rows/종료 | 제한된 page·Rows/Close·취소·같은 Tx 수명/foreign pool 재사용 | 끝난 Scope·누락 Tx·pool fallback 거절, goroutine/connection 유출 없음 |

실제 advisory key-space/고정 byte 변환·다중 key의 실제 signed64 정렬/중복 제거는 알고리즘 확정 뒤 별도 vector와 경합 사례가 필요하다.
모든 FK/trigger/cascade·전체 production writer·공유 자원 adoption을 이 synthetic fixture가 대표하지는 않는다.

## UNKNOWN·계획·성능을 분리

기존 Runner의 UNKNOWN 분류/원 fence 복구를 유지한다. callback 오류를 commit 응답 유실로 대체해 UNKNOWN을 검증했다고 하지 않는다.
새 UNKNOWN 효과 실험을 포함하려면 fault 지점·실제 commit 여부의 독립 관측·원 operation receipt·유한 recovery를 별도 명시한다. 단순 SELECT miss는 rollback 증거가 아니다.
EXPLAIN은 실제 query/parameter·row 규모·buffers/실행 plan을 기록하는 별도 수용이다. 작은 fixture에 index가 존재하는 사실만으로 planner 사용·처리량·메모리 상한을 주장하지 않는다.
global profile row와 advisory lock 비용/혼잡·정비 drain/삭제 SLA는 실제 부하/운영 계획이다. 첫 기술 실험의 성공 기준에 임의 latency 목표를 끼워 넣지 않는다.

## 산출물과 종료 기준

후속 실험에는 실행 source/head·DB 버전/격리 schema·실행 명령·실제 성공/실패/skip·barrier/상태 관측·검증 범위/제약을 기록한다.
DB-required 모드에서 skip을 성공으로 보고하지 않는다. 실패는 로그/자기 fixture DB 상태로 원인을 확인한다. secret/DSN/실제 key는 출력하지 않는다.
이 계획은 기존 WFP-P03/P06~09/P11/P12·ADR-0001의 기술 assertion에 연결한다. 새 public Scenario ID를 만들거나 TR-ACC 삭제/재처리 업무 수용 완료로 표기하지 않는다.
업무 구현 전환·실제 FK/DB history·단일 writer 인계·HTTP/authority/Compute·backup restore/E2E는 별도다. 다음은 이 기술 실험의 구체 구현 범위와 미채택 제품 정책의 결정을 각각 정리하는 것이다.
