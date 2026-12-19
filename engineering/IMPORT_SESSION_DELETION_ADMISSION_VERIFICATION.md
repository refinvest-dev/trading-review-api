# ImportSession 삭제 접수와 상위 위임 검증

[ADR-100 접수 설계](../docs/design/workflow-deletion-storage/import-session-admission.md)의 접수·저장과
[상위 삭제의 위임 설계](../docs/design/workflow-deletion-storage/import-session-execution.md#나중에-접수된-bookaccount-삭제) 중
접수 Tx 부분을 구현했다. [구현 순서](../docs/design/workflow-deletion-storage/import-session-execution.md#구현-순서)의 3이다.
접수는 [bootstrap 조립](../internal/bootstrap/session_deletion.go)의 in-process 기능이며 Main·HTTP에 연결하지 않았다.
Member `ImportSession DELETE` 잠금 함수는 아직 채택되지 않아 호출자가 주입한다.

## 구현 범위

- **접수와 재호출.** `deleteTradingImportSession` namespace와 Core fingerprint를 쓴다. 키를 선점한 뒤 원 요청을 확인하고,
  없으면 Account control → Account → Book → Session → Artifact 순서로 잠근다. ID 없는 실행으로 신규 접수인지 확인한 뒤
  ID를 발급해 다시 검사한다. commit 응답을 잃으면 같은 키로 한 번 조회하고, 확인하지 못하면 결과 미확정 오류를 반환한다.
- **차단과 작업 집합.** Session 차단·세대·tombstone·요청·키 매핑·작업 항목을 한 Tx에 저장한다. 진행 중인 Run·dispatch는
  `OBSOLETE`로 바꾸고 읽기 grant를 지운다. Session의 상태와 실패 필드는 그대로 둔다.
- **inventory.** Run identity에 Revision 연결이 없으므로 Book에 identity가 하나도 없을 때만 0을 저장한다.
  있으면 접수하지 않는다.
- **상위 위임.** Book 접수와 Account의 내부 Book 접수는 Session Worker가 선점할 수 있는 요청이 있는 Session을 작업 집합에서
  빼고 `trading_deletion_delegated_sessions`에 기록한다. 요청 시점 count에는 위임한 Session도 포함한다.
  작업 집합이 없는 요청, legacy `IMPORT_SUBTREE`, 완료된 요청은 위임하지 않는다.

## migration

| migration | 내용 | 필요한 코드 |
|---|---|---|
| [tradingrecord/0010](../migrations/tradingrecord/0010_import_session_deletion.sql) | 위임 테이블, 재처리의 Session 작업 집합 | Book·Account·Session 접수 |
| [analysis/0002](../migrations/analysis/0002_session_deletion_inventory.sql) | Analysis의 Session 작업 집합 | Session 접수 |

**0010은 이 변경의 Book·Account 접수를 실행하기 전에 적용해야 한다.** migration을 파일별로 지정하는 integration E2E에도
추가가 필요하며, 이 변경은 integration 저장소를 수정하지 않았다.

## 상위 실행은 아직 위임을 대조하지 않는다

위임이 있는 Book·Account 삭제는 `VerifyComputeRuntime`에서 저장 불일치 오류를 반환한다. 원장을 지우거나 체크포인트를
기록하기 전이다. [구현 순서](../docs/design/workflow-deletion-storage/import-session-execution.md#구현-순서)의 4를 반영하기
전에는 Session 삭제 접수를 켜지 않는다. 현재는 Session 접수를 노출하지 않고, Core가 만든 요청은 Go 작업 집합이 없어
위임 대상이 아니다.

## 격리 PostgreSQL 결과

로컬 PostgreSQL 17의 임시 스키마에서 실행했다. Member 권위는 테스트용 정책 행이다.
테스트는 [접수](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_admission_test.go),
[거절·경합·commit 유실·위임](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_admission_guard_test.go),
[상태·범위·inventory](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_admission_scope_test.go),
[상위 실행 중단](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_delegation_execution_test.go)이다.

| 시나리오 | 관측 결과 |
|---|---|
| 정상 접수 | 원본 2개·Revision 1개 고정, Session 상태·실패 필드 유지, dispatch 폐기와 grant 삭제 |
| 다섯 Session 상태 | 모두 접수되고 상태·실패 코드가 그대로다. |
| 키와 동시 접수 | 새 키는 원 요청에 결속, 다른 대상은 충돌. 같은 키와 다른 키의 동시 첫 접수에서 원 요청은 하나다. |
| legacy | 원본 행이 없는 `IMPORT_SUBTREE / LEGACY_PARTIAL` 영수증을 그대로 반환한다. |
| 거절 | 권위·owner·부모 차단·요청 없는 차단·Run 세대 불일치·잘못된 키에서 아무것도 저장하지 않는다. |
| 다른 Session | 같은 `recordId`는 접수하고, 이 Session의 evidence를 쓰는 다른 Revision은 거절한다. |
| inventory | 재처리·Analysis identity가 있거나 테이블이 없으면 거절한다. |
| 원자성 | Analysis 작업 집합 저장 실패는 전체 rollback이다. |
| commit 응답 유실 | 반영된 commit은 원 영수증으로 조정하고, 전송되지 않은 commit은 결과 미확정 오류이며 저장이 없다. |
| Raw-only 먼저 | Session 접수가 성공하고 두 요청의 작업 항목이 따로 남는다. |
| 상위 위임 | Book과 Account의 내부 Book이 위임한다. `FAILED` 요청은 위임하고, 선점할 수 없는 요청은 상위가 정리한다. |

## 전체 검사

2026-12-19에 Windows에서 실행했다.

| 검사 | 결과 |
|---|---|
| 변경한 Go 파일의 `gofmt`, `go build ./...`, `go vet ./...`, `internal/architecture` | 통과 |
| `bookdeletion` 전체(3개로 나눠 동시 실행) | 2건 실패 후 단독 재실행 통과. 하나는 Worker Main listener 오류(10014), 하나는 fixture 설치 실패로 원인을 확인하지 않았다. |
| `importcreate` 전체 | 로컬에서 package 제한 3분을 넘겼다. 3개로 나눈 실행에서 Main 시작 테스트 1건이 실패했고 단독 재실행은 통과했다. 이 변경은 해당 package를 수정하지 않았다. |
| 나머지 package | 통과 |

`상태·범위·inventory` 테스트는 전체 실행 뒤에 추가해 ImportSession 삭제 테스트만 따로 실행했다.

## 미실행

- `-race`와 CI. 이 변경 전 CI의 `bookdeletion` 실행 시간은 100초이며 package 제한은 3분이다.
- 업로드 등록·검증 접수·grant·발행 writer와의 경합, Book·Account 접수와의 양쪽 커밋 순서.
- TTL로 정리된 원본이 있는 Session, 상위 삭제가 지운 Session의 재호출, `ARCHIVED` 부모, generation·version 상한,
  정규화 전환 gate `paused` 상태.
- 실제 Core Member 잠금 함수·caller 권한, HTTP·Main·Core 중계, Session Worker, 서비스 E2E, 운영 DB.
