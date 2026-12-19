# ImportSession 위임의 상위 실행 대조 검증

[실행 설계](../docs/design/workflow-deletion-storage/import-session-execution.md#나중에-접수된-bookaccount-삭제)의 대조를
Book·Account 실행에 적용했다. [구현 순서](../docs/design/workflow-deletion-storage/import-session-execution.md#구현-순서)의 4이며,
[접수와 위임 기록](IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)의 후속이다. 이 검증 시점에는 Session Worker가 없었다.
후속은 [Session Worker 검증](IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)이다.

## 적용한 규칙

- **살아 있는 행.** 상위는 위임한 Session과 그 Run·attempt·dispatch·원본·Revision을 자기 작업 집합과 비교하지 않는다.
- **count.** 요청 시점 count와 작업 수를 비교할 때 위임한 Session·Artifact·Revision 수를 더한다.
- **대기.** Session 요청이 여섯 체크포인트로 완료되고 그 Session 행이 없어야 `COMPUTE_RUNTIME`부터 진행한다.
  그전에는 저장 불일치가 아니라 대기로 판정한다.
- **실패.** `FAILED` Session 요청은 같은 대상·generation의 remediation이 완료되면 해소된 것으로 본다.
  이 판정은 위임하지 않은 Session 요청에도 적용된다.

## migration과 권한

[tradingrecord/0010](../migrations/tradingrecord/0010_import_session_deletion.sql)은 이제 Book·Account **접수와 Worker 실행**
모두에 필요하다. Worker의 DB role에는 `trading_deletion_delegated_sessions`의 조회 권한이 있어야 한다.
운영 DB의 적용과 권한은 확인하지 않았다.

## 격리 PostgreSQL 결과

[상위 실행 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_delegation_execution_test.go)를
로컬 PostgreSQL 17의 임시 스키마에서 실행했다. Session Worker가 없어 테스트가 설계의 정리 순서대로 Session 행을 지우고
체크포인트를 기록한다. 상위 Book에는 위임한 Session과 상위가 직접 정리하는 Session이 하나씩 있다.

| Session 요청의 상태 | Book과 Account의 결과 |
|---|---|
| 진행 중 | 대기. 체크포인트와 원장 삭제 없음 |
| 완료 | `COMPLETED` |
| 완료했으나 Session 행이 남음, 체크포인트 5개 | 대기 |
| `FAILED`, remediation 진행 중 | 대기 |
| `FAILED`, remediation 완료 | `COMPLETED` |

대기하던 Book이 Session 완료 뒤 다시 `COMPUTE_RUNTIME`을 기록하는 것과, 독립 Book이 위임을 끝낸 뒤 Account가
완료하는 것도 확인했다.

## 전체 검사

2026-12-19에 Windows에서 실행했다.

| 검사 | 결과 |
|---|---|
| 변경한 Go 파일의 `gofmt`, `go build ./...`, `go vet ./...`, `internal/architecture` | 통과 |
| 전체 테스트 | 병렬 실행에서 8건 실패. 7건은 단독 재실행에서 통과했다. |
| `TestBookDeletionWorkerMainCompletesAndResumes` | Worker Main listener 오류(10014)로 간헐 실패. 번갈아 3회씩 실행해 이 변경과 `origin/main` 모두에서 통과와 같은 실패가 나왔다. |

## 미실행

- `-race`와 CI, 실제 Session Worker와의 동시 실행, 상위 24시간 기한 초과, 실제 Core 권위·서비스 E2E·운영 DB.
- 내부 Book이 여러 개인 Account, 위임 Session이 여러 개인 상위.
