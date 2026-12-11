# Book 삭제의 PURGING_PRIMARY 진입

`BookWorker.BeginPrimaryPurge`는 Go에서 접수한 원 Book 삭제를 `CANCELLING_JOBS`에서
`PURGING_PRIMARY`로 전이한다. 근거는 `COMPUTE_RUNTIME`과 `TEMPORARY_COPIES` 두 체크포인트다.
[삭제 실행 설계](../docs/design/workflow-deletion-storage/execution-and-checkpoints.md#db-purge와-단계-전이)

1. Account → Book → 삭제 요청 순으로 잠근다. 원 범위와 tombstone, lease 토큰, phase,
   version, generation을 대조한다. 잠금 뒤 PostgreSQL 시각으로 lease와 요청 시점부터
   24시간의 실행 기한을 검사한다.
2. 각 체크포인트가 유한한 시각으로 기록됐고, 그 시각이 접수 이후이면서 요청 수정 시각과
   현재 시각 이내인지 확인한다. 증거가 부족하면 현재 lease를 유지하고 대기한다. 손상된 증거에는
   정합성 오류를 반환한다. 현재 lease의 실행 기한 초과는 기존 terminal 실패 처리로 이어진다.
3. 두 증거가 유효하면 phase와 version, `updated_at`을 갱신한다. 기존 lease 토큰과 만료 시각은
   새 version에서 이어 쓴다. COMMIT 결과가 불명확하면 이전 lease로 다시 시도해 같은 토큰의
   정확한 다음 version을 복구할 수 있다. lease를 잃은 경우 새로 선점한 뒤 영속 phase를 확인한다.

전이 후에도 Book 접근 차단, tombstone, 원 작업 집합과 기존 체크포인트를 유지한다.
[PRIMARY_DATA 확정](BOOK_DELETION_PRIMARY_DATA.md)에서 대상 DB 행을 정리한다. Worker Main 스케줄링은 후속 작업이다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/primary_purge_test.go)는
두 실제 집계의 연계, 증거 0건·1건과 무관한 체크포인트, 잘못된 시각, 동일 토큰 재호출,
잠금 대기 중 lease 만료, 단계 UPDATE 실패, 24시간 기한과 두 COMMIT 결과 유실을 검증한다.
