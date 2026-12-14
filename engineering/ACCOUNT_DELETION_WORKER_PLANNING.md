# Account 삭제 Worker의 선점과 실행 계획

[Account 접수](ACCOUNT_DELETION_ADMISSION_VERIFICATION.md)가 저장한 원 요청과 작업 범위를
[내부 Worker](../internal/bootstrap/account_deletion_worker.go)가 소비한다. 작업 계획은 `REQUESTED`와
`CANCELLING_JOBS`에서 제공한다. 선점과 대기는 이후 두 purge 단계에서도 원 요청을 재개한다.

| 트랜잭션 | 권위와 처리 |
|---|---|
| 선점 | 현재 기한·due·lease와 Go 원 Account 요청의 tombstone·원 workset·재처리 inventory 표시를 확인한다. `FOR UPDATE SKIP LOCKED`로 요청 행 하나에 토큰과 만료를 저장한다. |
| 계획 | 공유 Account 제어 행 → live Account → 원 요청 순으로 잠근다. Account generation과 현재 lease·phase·version을 대조하고, 첫 계획에서 요청 시점의 Book 범위를 확인한 뒤 `CANCELLING_JOBS`로 전이한다. |
| 대기 | 현재 lease를 반환하고 다음 시각을 원 요청의 24시간 기한 이내로 저장한다. 정상 대기에서는 실패 횟수를 유지한다. 기한에 도달하면 원 요청에 `FAILED`와 `DELETION_PARTIALLY_COMPLETED`를 기록하고 차단·count·작업 범위를 보존한다. |

첫 계획의 COMMIT 응답을 잃으면 같은 토큰과 최초 버전으로 한 번 전이된 현재 계획을 다시 읽을 수 있다.
재시작 후 선점은 현재 phase·version을 유지하고 새 토큰을 발급한다. 이전 lease는 계획이나 대기 시각을 변경할 수 없다.

Book ID 순으로 한 페이지에 최대 100개를 읽으며 미확인 원 요청이 한 건이라도 있으면 별도 표시를 반환한다.

| 분류 | 의미 |
|---|---|
| `INTERNAL` | 원 Account 작업 범위에 등록된 live Book. 원 owner·Account·Book generation과 현재 행이 일치한다. |
| `WAITING` | 정확히 연결된 독립 Book의 정리가 진행 중이다. |
| `PROOF_REQUIRED` | 정확히 연결된 독립 Book이 `COMPLETED`이고 Book 행이 제거됐다. 해당 작업의 전체 부재 증거를 별도로 검증해야 한다. |
| `RECOVERY_REQUIRED` | Book 관계·generation·tombstone이 불일치하거나, 독립 Book 요청이 실패했거나, 접수에서 복구 대상으로 남긴 Book이다. |

계획은 I/O 권한이나 완료 체크포인트를 발급하지 않는다.
[`PROOF_REQUIRED` 검증과 `ProofRecorded`](ACCOUNT_DELETION_BOOK_DEPENDENCY_VERIFICATION.md)를 내부 Worker에 연결했다.
[`INTERNAL` Book의 Normalization 정리](ACCOUNT_DELETION_INTERNAL_NORMALIZATION_VERIFICATION.md)는
한 호출에 한 Run을 처리한다. [Account 행 제거](ACCOUNT_DELETION_PRIMARY_DATA.md)와
[완료](ACCOUNT_DELETION_COMPLETION.md)는 보존된 Account 제어 행을 사용한다.
[`cmd/worker` 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)은 명시 모드에서 원 요청을 자동 선점한다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_worker_test.go)에서
요청 잠금 건너뛰기, 재선점과 stale lease, 첫 계획 COMMIT 응답 유실, 제어 행 경합, bounded 페이지,
미확인·실패·완료 Book 분류, count 불일치, 정상 대기와 원 기한 초과를 검증한다.
