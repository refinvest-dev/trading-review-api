# Account 삭제의 PURGING_PRIMARY 진입

[`BeginPrimaryPurge`](../internal/workflow/application/deletion/account_primary_purge.go)는
[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)에 따라 원 Account
요청을 `CANCELLING_JOBS`에서 `PURGING_PRIMARY`로 전이한다.

1. 공유 Account 제어 행, live Account, 원 요청 순으로 잠근다. 원 scope·generation·tombstone과 현재
   token·version을 일치시키고 PostgreSQL 시각으로 lease 만료와 요청 후 24시간 기한을 검사한다.
2. 같은 트랜잭션에서 [`COMPUTE_RUNTIME`](ACCOUNT_DELETION_COMPUTE_RUNTIME_VERIFICATION.md)과
   [`TEMPORARY_COPIES`](ACCOUNT_DELETION_TEMPORARY_COPIES_VERIFICATION.md)의 기록 시각과 현재 근거를
   기존 집계 쿼리로 다시 확인한다. 독립 Book의 원 receipt 결속도 함께 검증한다. 미기록 체크포인트가 있으면
   현재 lease를 유지하고 대기한다. 저장된 체크포인트와 현재 근거가 충돌하면 정합성 오류를 반환한다.
3. 두 체크포인트가 유효하면 phase·version·수정 시각을 갱신한다. 기존 token·만료 시각은 새 version에서 이어 쓴다.
   COMMIT 결과가 불명확하면 같은 token과 직전 version으로 재호출해 정확히 다음 version을 복구할 수 있다.
   lease가 만료됐다면 다시 선점해 새 token으로 영속 단계를 확인한다.

이 단계는 Account 행, 접근 차단과 tombstone, 하위 정리 작업 집합을 보존한다.
[Account `PRIMARY_DATA` 확정](ACCOUNT_DELETION_PRIMARY_DATA.md)은 Book 범위 전체의 부재가 확인된 경우 Account 행을
제거하며 독립 Book의 보존 증거를 다시 검증한다.
24시간 기한에 도달한 Account는 기존 대기·실패 처리로 닫을 수 있다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_primary_purge_test.go)는
두 집계의 실제 저장 경로, 누락·오래된 근거와 늦은 업로드, 독립 Book receipt 변경, 잠금 대기 중 lease 만료,
기한 초과, 전이 write 실패, 동일 token 재호출, lease 재선점 및 COMMIT 응답 유실을 검증한다.
부재 근거는 fixture를 사용한다. [Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)이
이 전이를 호출한다. 실제 서비스 E2E는 후속이다.
