# Book 삭제의 DERIVED_RESULTS와 PURGING_OBJECTS 진입

`BookWorker.BeginObjectPurge`는 원 Book의 `PRIMARY_DATA`가 커밋된 뒤 `DERIVED_RESULTS`를
확정하고 `PURGING_OBJECTS`로 전이한다. 별도로 남아 있는 삭제 요청과 Book tombstone이 본체 제거
이후의 제어 근거다. [실행 설계](../docs/design/workflow-deletion-storage/execution-and-checkpoints.md#db-purge와-단계-전이)

1. 요청 행을 잠그고 owner·Book·generation, 현재 lease와 version, 24시간 기한을 확인한다.
   `COMPUTE_RUNTIME`, `TEMPORARY_COPIES`, `PRIMARY_DATA`의 기록 시각과 순서를 대조한다.
2. 원 Session·Artifact·Revision 수량, 임시 사본 목록, Revision 파일·spool·정규화 부재 시각,
   하위 삭제 증거를 확인한다. Record DB 행의 부재와 Session tombstone도 재검증한다. Analysis·재처리
   범위의 부재는 추정하지 않으며 접수 때 두 Run 집합이 비어 있다고 확인된 요청만 처리한다.
3. `DERIVED_RESULTS` 기록과 `PURGING_OBJECTS` 전이를 같은 Tx에서 커밋한다. 기존 토큰과 만료
   시각을 유지하고 version을 한 번 올린다. COMMIT 결과가 불명확하면 원 lease의 정확한 다음 version을
   확인해 재개한다. 기한을 넘긴 유효한 lease는 Book 행이 없어도 `PRIMARY_DATA`와 원 tombstone을
   검증해 기존 `FAILED` 처리로 이어진다.

Object locator와 `PENDING` ACK, 이전 체크포인트를 보존한다. [RAW_OBJECTS·RAW_KEYS](BOOK_DELETION_RAW_STORAGE.md)는
그 locator와 로컬 DEK 접근 증거를 검증한다. `COMPLETED` 판정은 후속 작업이다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/object_purge_test.go)는
원 상태 조회·재호출, 누락·손상 증거와 토큰 만료, phase와 체크포인트 쓰기의 rollback,
Book 제거 후 기한 초과 및 COMMIT 전후 응답 유실 복구를 확인한다.
