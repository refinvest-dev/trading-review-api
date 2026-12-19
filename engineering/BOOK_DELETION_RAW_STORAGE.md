# Book 삭제의 RAW_OBJECTS와 RAW_KEYS

`PrepareBookRawObjectWorker`는 운영자가 인계한 Core·Go 로컬 저장소에서 하나의 원본을 정리한다.
Go 저장소 identity와 양쪽 root를 확인하며 인계된 Core writer가 종료됐다는 전제를 사용한다.
Core의 과거 UUID 경로와 현재 Session 역할·Artifact에 묶인 경로를 지원한다.
[파생 결과와 Object 단계 진입](BOOK_DELETION_OBJECT_PURGE_ENTRY.md)

1. `PURGING_OBJECTS`의 원 요청·tombstone, 현재 lease와 기한, 유지된 파생 결과 증거를 확인한 뒤
   항목 하나를 고른다. 살아 있는 Artifact·업로드 후보 또는 다른 Artifact의 작업 항목과 locator가
   겹치면 보류한다. 확인되지 않은 NULL locator에는 Object 부재를 부여하지 않는다. 보존 만료로 이미
   정리된 Artifact의 항목은 [접수 때의 조건](../docs/design/workflow-deletion-storage/raw-artifact-parent-dependency.md#d6-보존-만료로-원본이-먼저-정리된-artifact)을
   만족할 때만 `verified_at`을 가진 채 들어오며, 양쪽 root의 실제 확인은 앞선 `TEMPORARY_COPIES`의 `RAW_SLOT`이 맡는다.
2. 트랜잭션 밖에서 지정 파일의 실제 부재를 양쪽 저장소에서 확인한다. Core의 Scope 잠금과 Go의
   publication 잠금을 사용하며 분리된 두 root에 같은 locator가 있으면 어느 파일도 자동 제거하지
   않는다. 두 root가 같은 물리 디렉토리인 경우를 구분한다.
3. 새 Tx에서 같은 항목·locator·lease·기한을 다시 확인한 뒤 `verified_at`을 기록하고 lease를
   반환한다. 이미 없어진 파일은 같은 요청으로 부재를 재확인할 수 있다. 의존성 실패는 기존
   `DELETION_EXECUTION_V1` backoff와 기한을 따른다.
4. 모든 Object 항목에 부재 증거가 있고, `PRIMARY_DATA` 이후 현재 DB에 대상 wrapped DEK를
   담을 Artifact 행과 읽기 grant, 미결 업로드 후보가 없는 것을 각각 확인한다. `RAW_OBJECTS`와
   `RAW_KEYS` 및 lease 반환을 함께 커밋한다. `RAW_KEYS`는 이 로컬 저장 방식의 live DEK 접근 범위다.
   공유 KEK는 다른 Artifact를 위해 계속 사용하며, backup 만료는 별도 수명주기를 따른다.

[격리 PostgreSQL·로컬 파일 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_objects_test.go)는
Core·Go·공유 root, locator 충돌과 다른 Session 범위, 미확인 NULL, lease·locator 변경,
Object 제거 후 DB rollback 및 재확인, 키 근거 누락과 두 체크포인트의 원자성을 검증한다.

요청은 `PURGING_OBJECTS` 상태에서 원 체크리스트를 보존한다. 이후
[Book 삭제 완료 판정](BOOK_DELETION_COMPLETION.md)이 이 근거를 사용한다. 외부 키 저장소와 Object 버전이
있는 저장소, 보존 만료·Raw-only로 설명되지 않는 과거 NULL locator의 근거 인계, 운영 root 인계·처리량과 Worker Main 연결은 후속 범위다.
