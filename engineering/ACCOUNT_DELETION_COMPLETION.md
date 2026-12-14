# Account 삭제의 PURGING_OBJECTS와 완료 판정

[`AccountWorker.BeginObjectPurge`와 `Complete`](../internal/workflow/application/deletion/account_completion.go)는
[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의
Account 행 제거 이후 구간을 처리한다. 기존 격리 구현에서 지원하는 Analysis·재처리 Run이 없는 범위에 적용한다.

1. **단계 진입**은 남겨 둔 Account 제어 행과 원 요청을 잠그고
   [`PRIMARY_DATA`](ACCOUNT_DELETION_PRIMARY_DATA.md), 실제 행 부재, 원 Book 범위, tombstone과 lease를 대조한다.
   내부 Book의 `DERIVED_RESULTS`·`RAW_OBJECTS`·`RAW_KEYS`는 실행 중 기록한 원 증거를 사용한다.
   내부 Book이 없으면 빈 범위 또는 독립 Book 전체의 원 완료 증거를 확인한 시각에 Account의 세 항목을 기입한다.
   독립 Book의 체크포인트는 해당 원 요청에 남긴다. 세 항목의 저장과 `PURGING_OBJECTS` 전이는 같은 Tx에서 커밋한다.
2. **완료**는 새 Tx에서 실제 Account·Book 행 부재, Account의 여섯 체크포인트, 독립 Book의 원 증거,
   Record·Analysis의 현재 부재를 다시 검사한다. Analysis는
   [Record 마이그레이션 0007의 읽기 전용 범위](../migrations/tradingrecord/0007_account_deletion_retained_book_scope.sql)로
   live Book이 제거된 뒤에도 원 요청과 Book의 관계를 확인한다.
3. **최종 저장**은 현재 token·version·만료와 원 24시간 기한을 조건으로 `COMPLETED`·`completed_at`·version,
   lease 반환, 일시 오류 해제와 완료부터 720시간 뒤의 backup 예정일을 한 번에 기록한다.
   원 요청·요청 시점 count·멱등 매핑·tombstone·공유 제어 행은 보존한다.

진입 응답이 유실되면 같은 token에서 한 버전 전이한 결과를 재확인한다. 만료 뒤 재선점하면 새 token으로
`PURGING_OBJECTS`부터 재개한다. 완료 COMMIT 결과가 불명확하면 원 삭제 key로 저장된 receipt를 확인한다.
원 기한이 지났다면 대기 처리에서 원 요청을 `FAILED`로 닫고 확인된 증거와 차단을 보존한다.

[격리 PostgreSQL 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_completion_test.go)은
빈 범위·완료된 독립 Book·내부 Book, 재선점과 stale lease, 부분 증거와 늦은 Analysis 자료 거절,
단계 진입·완료 rollback, COMMIT 응답 유실과 기한 초과를 다룬다. [Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)이
완료 판정을 호출한다. Account 삭제 HTTP, 실제 서비스 E2E와 운영에서의 backup 만료 추적은 후속 범위다.
