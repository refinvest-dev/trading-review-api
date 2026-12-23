# Account 삭제의 공유 PostgreSQL 제어 행

[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의 제어 기반이다.
[0003](../migrations/tradingrecord/0003_account_controls.sql)은 Account ID와 owner를 저장한다. Account·Member 행이
제거된 뒤에도 원 요청을 재개할 수 있도록 해당 행을 참조하는 FK를 두지 않는다. Account 상태·삭제 generation·권한 판단은
기존 Account와 tombstone·원 요청에 남는다.

## 잠금 순서

| 경로 | PostgreSQL 트랜잭션 |
|---|---|
| CreateAccount | 새 Account와 제어 행, 멱등 매핑을 함께 저장한다. |
| Book 생성·삭제 접수, Import 접수·Artifact 등록 | 현재 Member와 멱등 키를 각 경로의 기존 순서로 확인하고 제어 행 → Account → 필요한 Book·하위 행을 잠근다. |
| Analysis·재처리 Run 식별자 등록 | Record 등록 트리거가 제어 행 → Account → Book을 잠근 뒤 상태와 tombstone을 재확인한다. |
| Book 삭제 Worker | 선점은 요청 행에 lease를 기록한다. 계획·체크포인트·실패·완료는 제어 행을 먼저 잠그고, 해당 단계에 살아 있는 행이 필요하면 Account → Book을 잠근 다음 원 요청과 관계를 검증한다. |

존재가 확인된 Account의 제어 행이 누락되면 쓰기를 보류한다. 요청 시 새 제어 행을 만들지 않는다.
Book Worker는 Book과 Account가 모두 사라진 뒤에도 영속 관계에서 가져온 원 Account를 잠그고 자기 요청과 lease를 다시 검증한다.
Compute·Storage 호출은 기존대로 DB 트랜잭션 밖에서 수행한다.

## 적용 순서

1. 기존 Trading Review writer와 삭제 Worker를 중지하고 Core 스키마 위에 Go `0002`와 `0003`을 순서대로 적용한다.
   이미 적용된 migration은 건너뛴다. `0003`은 실제 Account 행에서 owner와 ID를 가져와 초기 제어 행을 채운다.
2. Analysis·재처리 식별자 등록 트리거가 설치된 환경은 [Record 등록 함수](../migrations/tradingrecord/0011_run_identity_guard.sql)를
   다시 적용한다. 함수 정의를 바꾸면 기존 두 트리거도 새 잠금 순서를 사용한다.
3. 현재 Account와 진행 중인 Book 요청의 원 parent를 제어 행에 owner까지 대조한다. 과거 Account 행이 이미 사라져
   제어 행을 만들 수 없는 요청은 인계에서 별도 확인하고 근거가 확정될 때까지 보류한다.
   검토 후 접수와 Worker를 활성화한다.

## PostgreSQL 수용 범위

- 시험용 Account 차단이 먼저 커밋되면 대기 중이던 실제 Book 접수는 차단 상태를 다시 읽고 거절한다.
- Book 접수가 먼저 커밋되면 공유 제어 행을 기다린 Account 트랜잭션이 원 Book 삭제 관계를 읽을 수 있다.
- 두 Root가 사라진 뒤에도 Book Worker가 같은 제어 행에서 대기한다. 제어 행 누락과 Account 생성 중 제어 행 쓰기 실패도 검증한다.
- Run 등록 트리거가 제어 행을 기다린 뒤 Account 차단을 재확인한다.

[Book/Account 경합](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_control_test.go)과
[Run 등록 경합](../internal/modules/tradingrecord/tests/integration/bookdeletion/run_membership_guard_test.go),
[Account 저장 검증](../internal/modules/tradingrecord/tests/integration/accountcreate/storage_test.go)으로 확인한다.
[Account 내부 접수와 독립 Book 권위](ACCOUNT_DELETION_ADMISSION_VERIFICATION.md)는 후속 구현 기록을 참고한다.
미이관 writer·부하와 운영 적용은 후속이다.
