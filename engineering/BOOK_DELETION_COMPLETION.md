# Book 삭제 완료 판정

`BookWorker.Complete`는 기존 lease로 `PURGING_OBJECTS`의 원 Book 삭제 요청을 완료한다.
대상은 기존 실행 단계에서 지원하는 범위인 Analysis·재처리 Run이 없는 Book과 인계된 로컬 저장소다.
[정본 삭제 상태와 backup SLA](https://github.com/refinvest-dev/context/blob/7763432eb8d87cd944ed52d6998b9b5948caae85/docs/TRADING_DATA_LIFECYCLE.md#72-deletionrequest)를 따른다.

1. Record는 같은 요청의 tombstone과 generation, lease token·version·만료, 원 24시간 deadline을 검증한다.
   `TEMPORARY_COPIES`·`COMPUTE_RUNTIME`·`PRIMARY_DATA`·`DERIVED_RESULTS`와 고정된 작업 집합을 대조한다.
2. 같은 Tx에서 `RAW_OBJECTS`·`RAW_KEYS`가 함께 기록됐고 대상별 Object 부재 근거와 live Artifact·grant·후보
   부재가 유효한지 다시 확인한다. Record 데이터, Session tombstone, 미해결 하위 삭제와 재처리 목록을 확인한다.
   정규화 ACK 봉투는 정리 여부와 별도로 원 disposition을 유지하는 제어 데이터다.
3. Record의 CAS와 Analysis의 빈 작업 집합·현재 Run 부재 확인을 한 Tx에 묶는다.
   Analysis 확인에 실패하면 Record의 상태 변경과 lease 반환을 함께 롤백한다.
4. 완료하면 `completed_at`, 상태, version, lease 반환, 일시 오류 해제, backup 예정일을 한 번에 저장한다.
   기존 Core처럼 `backup_purge_due_at`은 완료 시각부터 720시간이다. 실제 backup 만료는 별도로 추적한다.
   원 요청·count·체크포인트·멱등 매핑과 tombstone을 보존한다.

두 raw 체크포인트가 아직 없으면 lease를 그대로 유지한다. 한쪽만 있거나 증거가 맞지 않으면 오류다.
기한이 지난 현재 요청은 기존 deadline 실패 경로를 사용한다. COMMIT 응답을 잃으면 결과를 확정하지 않고,
원 삭제 key로 권위 DB의 기존 receipt를 다시 확인한다. 완료된 요청은 재선점되지 않는다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/completion_test.go)는
완료 receipt와 보존 항목·30일 backup 예정일, 미완료·불일치·뒤늦은 locator 참조, Analysis 검증 실패에 따른 Record rollback,
lease 만료·업무 deadline, 실제 COMMIT 응답 유실의 복구를 확인한다.
[명시 Worker 실행](BOOK_DELETION_WORKER_RUNTIME.md)이 완료 판정을 호출한다. 외부 저장소·키 저장소와
Run이 있는 Analysis·재처리 삭제의 완료 증거는 후속 범위다.
