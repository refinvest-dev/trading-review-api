# Account 삭제 접수와 요청 시점 범위

[ADR-096](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의 Go 내부 접수 경로다.
[조립 함수](../internal/bootstrap/account_deletion.go)가 같은 READ COMMITTED Tx에 Record의 접수·재처리 저장소와
Analysis의 inventory 저장소를 바인딩한다. 호출자는 새 Snowflake 후보와 해당 Tx에 바인딩할 Account 삭제 Member 검증 함수를 공급한다.
격리 접수와 [Account DELETE HTTP](ACCOUNT_DELETION_HTTP_VERIFICATION.md)는 PostgreSQL Member fixture로 권위 행을 잠근다.
공개 활성화에는 Core 권위 함수·Main 등록과 Core 중계가 필요하다.

## 원 요청과 정리 범위

1. Member 권위와 `deleteTradingAccount`의 owner·키 namespace를 확인한다. Kotlin과 같은 SHA-256 framing으로 대상 ID를 비교한다.
   같은 키는 현재 원 요청의 ID·상태·checkpoint·기존 count를 재조회하므로 Account 행이 이미 제거된 legacy replay도 가능하다.
2. 새 접수는 공유 제어 행 → Account → Book 순서를 따른다. Account 차단과 generation·tombstone, 요청·일곱 count, 작업 범위와
   멱등 매핑을 같은 Tx에 저장한다. Module 저장 실패나 commit 실패 시 잠정 receipt를 반환하지 않는다.
3. 현재 행이 남아 있는 Book은 삭제 상태와 무관하게 한 번 센다. Record가 직접 담당할 Book의 Session·원본 locator·Revision과
   Normalization 시도·Dispatch·임시 사본 식별자는 기존 Record task 형식에 고정한다. 새 Book DELETE나 별도 공개 키는 생성하지 않는다.
   Account와 Book의 삭제 generation은 각 원 요청에 그대로 보존한다.
4. 기존 독립 Book 삭제는 정확한 원 요청·Book generation·tombstone을 확인해 의존성으로 연결한다. Book 행이 이미 제거된 경우는
   count에서 빠져도 의존성으로 남는다. 같은 owner의 과거 요청에 확인된 parent가 없으면 복구 후보를 기록한다.
   복구 후보에는 Book 제거 권한이 없다.
5. Analysis와 재처리는 각자 현재 논리 Run ID 집합과 count를 보존한다. Analysis는 Record가 공개한 Account–Book ID projection을
   공유 잠금 아래 읽는다. Run membership은 요청 시점의 기록이며, 실제 정리 주체는 Record에 저장한 독립 Book 의존성으로 판정한다.

살아 있는 상위 Account가 차단된 뒤 기존 Book Worker는 같은 제어 행 아래 Account tombstone·원 Account workset과 Book 의존성을
대조한다. 해당하는 경우에만 원 Book 요청의 현재 lease로 진행한다. 일반 조회·새 Book 접수는 기존 차단 규칙을 따른다.

## 적용과 검증

- Account 접수는 기존 기준 스키마와 Book 원 관계·공유 제어 행 위에 [Record 0004](../migrations/tradingrecord/0004_account_deletion_worksets.sql) 및
  [Analysis 0001](../migrations/analysis/0001_account_deletion_inventory.sql)과 기존 Run inventory 스키마가 필요하다.
- [실제 PostgreSQL 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_admission_test.go)은 두 커밋 순서,
  빈 Book과 삭제 중인 Book의 count, 제거된 Book과 미확인 요청의 차이, 독립 Book의 lease 권위, legacy receipt replay 및 Analysis 저장 실패
  시 전체 rollback을 확인한다.
- [Account Worker의 선점과 실행 계획](ACCOUNT_DELETION_WORKER_PLANNING.md)은 후속 구현 기록을 참고한다.
  실제 정리·완료, 복구 대상의 운영 처리, 실제 Member 권위·외부 HTTP 및 운영 인계는 별도 범위다.
