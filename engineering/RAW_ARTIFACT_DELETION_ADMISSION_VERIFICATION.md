# Raw-only 삭제 접수 검증

[ADR-098 저장 설계](../docs/design/workflow-deletion-storage/raw-artifact-admission.md)의 접수 범위를
[TradingRecord 조립 진입점](../internal/modules/tradingrecord/raw_artifact_deletion.go)에 연결했다.
호출자는 검증된 Member revision과 최초 접수용 Snowflake를 전달하며, 주입된 Member 검증은 접수 Tx에서 원 revision과
현재 정책 행을 맞춘다. 조회는 기존 상태 GET 계약을 사용하고 이 기능은 격리된 in-process 접수로 제공한다.

## 트랜잭션과 고정 범위

- **접수와 재호출.** Core의 `deleteTradingSourceArtifact` namespace와 fingerprint를 사용한다.
  키 선점 승자는 같은 트랜잭션에서 request ID를 결속한다. 새 키는 같은 대상의 원 요청에 결속하며, 기존 scope와
  owner의 원 요청을 확인한다. 보존된 legacy 요청은 원본 행을 요구하지 않는다. 손상 매핑은 새 요청을 만들지 않는다.
- **차단과 작업 항목.** 현재 Member·Account 제어·Book·Session·Artifact를 검증하고 대상의 차단, Session의 원자적 세대
  증가, 원 request·count·tombstone·workset을 함께 저장한다. 대상에 의존하는 정규화 실행이 있으면 발행을 차단하고,
  검증 중인 영향 Session에 `SOURCE_ARTIFACT_DELETED`를 저장한다. Run 입력의 세대와 각 삭제 요청의 세대는 별도로 고정한다.
- **불명 legacy 입력.** Core가 저장한 숫자 artifact ID와 role로 Run의 대상 의존성을 판정한다. 확인하지 못한 Run은
  로컬 실행을 차단하고 별도 복구 대상으로 보존한다. 확인된 Run만 원격 정리용 task에 기록한다. 기존 Revision과 관계없는
  원본·Run·grant의 저장 행을 유지한다.

기존 요청·체크포인트·task 테이블을 사용한다.
[추가 DDL](../migrations/tradingrecord/0008_raw_artifact_deletion_details.sql)은 원 artifact version, 재조사가 필요한
Run ID와 정확히 일치하는 업로드 후보의 저장소·locator만 보존한다. 운영 DB에 적용하기 전 기존 기준 schema와 권한을 검증한다.

## 격리 PostgreSQL 결과

[접수 통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_admission_test.go)와
[커밋 유실 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_commit_recovery_test.go)를
로컬 PostgreSQL의 임시 스키마에서 실행했다. 권위는 테스트용 Member 정책 행이며 실제 Core Authority 엔드포인트는
호출하지 않았다.

| 시나리오 | 관측 결과 |
|---|---|
| 정상 접수 | 원본 1개 집계, 원본·대상 Run 작업과 후보 관계 고정, 별개 원본·Run·grant·발행 이력 보존 |
| 원 키·다른 키의 동일 대상 경합 | 요청 하나로 수렴. 같은 키를 타 대상에 사용하면 충돌. legacy FAILED 재호출과 손상 매핑 오류도 확인 |
| 권위·상위 상태 | Member의 차단과 접수의 양쪽 잠금·커밋 순서, 차단 후 재호출 거절, Book과 Raw-only의 두 접수 순서, ARCHIVED 부모 거절 |
| 쓰기 실패 | 사본 작업 INSERT의 제약 오류로 요청·키·tombstone·Session/Artifact 변경 전부 rollback |
| 불명 입력과 공유 Run | 불명 Run을 원격 task에 넣지 않고 복구 대상으로 고정. 두 원본의 요청 세대가 달라도 같은 Run의 source generation은 유지 |
| 커밋 응답 유실 | COMMIT 완료 응답을 감춘 경우 원 요청 재호출. COMMIT이 전송되지 않은 경우 같은 키의 재접수. 둘 다 결과 미확정 오류 확인 |

[내부 HTTP와 Main 선택](RAW_ARTIFACT_DELETION_HTTP_VERIFICATION.md)은 후속 기록에서 연결했다.
실제 Core 중계·Member 권위 DB 권한, Worker claim과 사본·키·Compute의 실제 부재, 기존 상태 GET과
E2E 수용, 상위 Worker의 Raw-only 부재 증거 소비는 후속이다. Core·Go Writer의 운영 인계도 별도 범위다.
