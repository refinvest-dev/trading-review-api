# 트랜잭션 설계 — 방식 미확정

## 고정 요구사항
동일 DB의 Record/Analysis 변경은 동일 실제 Tx에서 전부 Commit 또는 Rollback한다.
교차 Workflow가 원자적 경계를 결정하고 모듈 참여 메서드는 별도 Commit하지 않는다.
외부 Compute/Storage I/O는 Tx 밖에서 한다. 원자적 저장의 Tx 누락은 오류이며 Pool fallback 금지.
종료된 scope 재사용, 중첩 Tx, callback 내 비동기 goroutine DB 접근은 초기 구현에서 거절한다.
오류/취소/panic에서 rollback·자원 정리를 시도하고 원래 원인을 보존한다.
취소된 요청 Context 때문에 cleanup 자체가 무력화되지 않도록 제한된 cleanup context를 검토한다.
Commit 응답 유실은 업무 실패로 단정하지 않고 멱등 키/영속 상태 재조회로 복구한다.

## 대안
| 후보 | 장점 | 주의점 |
|---|---|---|
| WithinTx(ctx, callback), Context scope | 작은 구조적 인터페이스, 모듈 간 전달 쉬움 | 암묵적 Tx, scope 유출, runtime 누락 검사 |
| 명시적 opaque Tx scope | 참여 여부가 시그니처에 보임 | 여러 port로 전달, 공용 기술 타입 의존 |
| Tx-bound Unit of Work/Store 제공 | Tx 없는 Store 호출을 줄임 | 모듈별 Store 조립 복잡, 거대 UoW 위험 |

아직 어느 방식도 채택하지 않았다. pgx.Tx를 domain/application contract에 노출하는 방식은 피한다.
pgx.Tx는 인터페이스다. platform/database가 실제 pool/tx 생성·해석·종료를 소유한다.
읽기 전용 Pool 조회와 Tx 필수 저장의 API를 구분한다. scope가 다른 pool/DB에서 만들어졌으면 거절한다.

## 결정 gate
최소 두 모듈의 작은 실제 PostgreSQL spike로 대안을 평가한다. 실제 업무 패키지를 미리 채우지 않는다.
Record 성공 후 Analysis 실패 → 전부 rollback, 성공 → 함께 commit, Tx 없음/중첩/종료 후 재사용,
callback 오류/취소/panic, 다른 DB scope, commit 불명확성 복구를 검증한다.
선택 이유와 scope 수명·오류 계약을 로컬 구현 ADR에 기록한 후 production abstraction을 만든다.
공유 원자성/제품 상태 계약이 바뀌는 결정은 context ADR로 승격한다.

## DB 잠금
Account/Book/Raw scope를 함께 다루는 잠금 계층과 같은 레벨의 정렬 기준을 SQL 설계에서 확정한다.
모든 접수/발행/삭제/권한 발급 write가 참여해야 한다. READ COMMITTED에서 단순 COUNT 후 INSERT는
요청 시점 checklist를 고정하지 못한다. 같은 Guard로 대상 변경을 직렬화하고 count와 대상 목록을
같은 Tx에 저장하는 방식을 검증한다. 정확한 SQL·lock mode는 미확정이며 추측해 구현하지 않는다.

## Go 적용 시 확인

Context에 Tx를 넣는 방식은 편의상 기본 선택으로 삼지 않는다. Context를 optional dependency
전달에 사용하지 말라는 표준 지침을 고려해 명시 scope/UoW와 비교하고 선택 이유를 남긴다.
scope가 Context에 있어도 Tx 자체의 병렬 안전성을 뜻하지 않는다. 동일 callback goroutine에서
DB 작업을 순서대로 수행하며 cleanup·panic·취소 계약은 [Go 설계](11-go-design.md)를 따른다.
Tx 오류가 retryable이어도 외부 I/O가 포함된 전체 Use Case를 무조건 재실행하지 않는다.
DB-only 재시도와 Commit 결과 불명확 재조회를 구분한다.
