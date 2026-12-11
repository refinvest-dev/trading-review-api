# Book 삭제의 COMPUTE_RUNTIME 체크포인트

`BookWorker.VerifyComputeRuntime`은 `CANCELLING_JOBS`인 원 Book 삭제의 실행 부재 증거를
집계한다. Account → Book → 삭제 요청 순으로 잠그고 현재 lease·version·generation과
원 tombstone을 확인한다. [Run별 원격 부재 확인](BOOK_DELETION_NORMALIZATION_RECEIPT.md)에서
같은 요청과 Run identity로 확인한 시각을 작업 행에 저장한다.

- 접수 시 고정한 Session, 정규화 Run·attempt, dispatch를 잠금 아래 여전히 남아 있는 행과
  대조한다. Run의 source deletion generation도 비교하며 Book의 현재 generation은 별도로
  취급한다. 0건도 접수 작업 집합과 실제 범위를 대조한다.
- 대상마다 시각이 유효한 Compute 부재 증거가 필요하다. 목록이나 증거가 손상되면 정합성 오류를
  반환한다. Analysis·재처리 Run 또는 증거가 해결되지 않은 하위 삭제가 있으면 보류한다.
  Analysis·재처리 범위는 같은 접수 Tx에서 저장한 영향을 받은 Run 개수를 사용한다.
- 새 체크포인트는 같은 Tx에서 lease를 반환한다. 미완료와 이미 기록된 체크포인트의 재호출은
  현재 lease를 보존한다. 새 체크포인트 쓰기가 실패하면 lease 반환도 rollback된다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/compute_runtime_test.go)에서
HTTPS fixture의 `ABSENT`를 기존 Run 경로로 저장한 뒤 집계를 검증한다. 0건, 누락·불일치·추가
대상, 잘못된 시각, Analysis·재처리 보류, 재선점과 재호출, lease 만료 및 저장 실패도 확인한다.

이 집계의 결과는 `CANCELLING_JOBS`에 기록한다. [PURGING_PRIMARY 진입](BOOK_DELETION_PRIMARY_PURGE_ENTRY.md)은
`TEMPORARY_COPIES`도 함께 확인한다. Analytics·재처리의 전체 부재 증거, 운영 Worker 스케줄링과
단일 writer 인계는 후속이다.
