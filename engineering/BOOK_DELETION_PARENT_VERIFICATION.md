# Book 삭제의 원 Account 관계

[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의 첫 구현 범위다.
Record는 Book 삭제 접수에서 잠근 Book의 owner·Account·Book과 원 요청·새 삭제 generation을
[Go 소유 관계](../migrations/tradingrecord/0002_book_deletion_parents.sql)에 저장한다. 요청·차단·tombstone·작업 범위·멱등 매핑과 함께 commit한다.
Session 개수에 관계없이 한 행을 쓰며, FK는 보존할 원 삭제 요청에 건다. 접수 후 관계를 갱신하는 Store 경로는 없다.

Worker는 원 요청과 owner·Book·generation이 일치하는 관계에서 Account를 읽어 lease에 고정한다.
계획·전이·checkpoint SQL이 lease와 관계를 다시 대조한다. Book 행을 사용하는 단계는 기존 Account→Book→요청 잠금을 유지하고
살아 있는 Book의 상위 Account를 검증한다. Book 행 제거 이후에는 원 요청과 관계를 잠그고, 캡처된 Session이 있으면 각각
저장된 Book·Account와 일치하는지 확인한다. 관계가 누락되거나 owner가 다르면 해당 요청을 새로 선점하지 않는다.
같은 키의 기존 접수 응답은 원 요청에서 계속 읽을 수 있다.

## 적용 순서

1. 삭제 writer와 Worker를 중지하고 Core Trading Review baseline 위에 `0002`를 적용한다. 신규 Go Book 삭제 접수와 Worker 모두 이 스키마가 필요하다.
2. 기존 Go 원 요청이 있다면 Record/Reprocessing inventory 스키마에서 [복구 SQL](sql/book-deletion-inventory/recover-parents.sql)을 실행한다.
   원 tombstone과 Go의 고정 작업 범위가 일치하고, 현재 차단된 Book 행 또는 `PRIMARY_DATA`와 일관된 Session 작업 범위로
   Account를 확인할 수 있는 요청만 채운다. 같은 SQL을 재실행해도 기존 관계는 덮어쓰지 않는다.
3. 비terminal Go 원 요청과 관계를 요청 ID·owner·Book·generation으로 대조해 미해결 요청을 식별한다.
   Book과 Session 근거가 모두 사라진 과거 요청은 별도 검증이 필요하며, 관계를 확보할 때까지 Worker 진행을 보류한다.
   새 버전의 접수와 Worker를 활성화하기 전에 검토 결과를 확인한다.

## 검증과 후속 범위

격리 PostgreSQL에서 관계 저장 실패 시 접수 rollback, Session이 없는 Book의 실제 primary purge 및 Worker 재선점,
이전 lease·다른 Account·다른 owner·누락 관계·Session parent 불일치 거절을 검증한다. 과거 요청 복구는 Book이 살아 있는
경우와 primary purge 이후 Session 증거가 남은 경우를 확인하고, 두 근거가 없는 요청의 복구는 거절한다.
[접수·재개 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/parent_test.go)와
[Object purge 회귀](../internal/modules/tradingrecord/tests/integration/bookdeletion/object_purge_test.go)에서 검증한다.

[공유 Account 제어 행과 경합](ACCOUNT_DELETION_CONTROL_VERIFICATION.md)은 후속 구현 기록을 참고한다.
Account 차단 후 live 단계의 독립 Book Worker 권한, Account 접수·Worker와 운영 DB 적용은 별도 범위다.
