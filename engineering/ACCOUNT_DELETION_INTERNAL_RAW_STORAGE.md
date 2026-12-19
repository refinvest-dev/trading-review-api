# Account 삭제에 포함된 Book의 RAW_OBJECTS와 RAW_KEYS

[`ProcessInternalRawObject`와 `VerifyInternalRawStorage`](../internal/workflow/application/deletion/account_raw_storage.go)는
[내부 Book의 DB 부재](ACCOUNT_DELETION_INTERNAL_BOOK_PRIMARY_DATA.md)가 확인된 뒤 원 Account 요청으로
원본과 키 접근을 정리한다. 이 단계의 Account는 `PURGING_PRIMARY`에 머문다.

1. 공유 Account 제어 행과 live Account, 원 요청을 잠근다. 원 tombstone·phase·token·version·기한, 내부 Book별
   DB 부재 기록과 실제 DB 상태, 캡처된 Session·Object·copy 범위를 대조한다.
2. 원본 locator 하나를 [기존 Book 저장소 어댑터](BOOK_DELETION_RAW_STORAGE.md)에 전달한다. 살아 있는 Artifact나 미결
   업로드 후보, 다른 Artifact와 공유하는 locator가 있으면 대기한다. 미확인 NULL locator에는 부재 증거를 기록하지
   않는다. 보존 만료로 이미 정리된 Artifact의 작업만 [접수 때의 조건](../docs/design/workflow-deletion-storage/raw-artifact-parent-dependency.md#d6-보존-만료로-원본이-먼저-정리된-artifact)에
   따라 요청 시각의 `verified_at`을 가지며, locator 없는 작업의 다른 시각은 거절한다. 양쪽 root의 실제 확인은 앞선
   `TEMPORARY_COPIES`의 `RAW_SLOT`이 맡는다. Core와 Go의 인계된 로컬 root에서 실제 부재를 확인하는 파일 작업은 DB 트랜잭션 밖에서 수행한다.
3. 새 트랜잭션에서 같은 항목·locator·lease·기한과 사용 여부를 다시 확인한다. `ABSENT`에서만 Object 작업의
   `verified_at`을 lease 반환과 함께 기록한다. 정상 대기는 5초 뒤로 예약하고 실패 횟수를 유지한다.
   파일 제거 뒤 결과 저장이 실패했다면 같은 locator로 다시 실제 부재를 확인한다.
4. 내부 원본이 모두 사라졌고 로컬 wrapped DEK를 담는 Artifact, 읽기 grant와 미결 업로드 후보가 없음을 확인한다.
   독립 Book의 원 완료 receipt와 전체 부재 증거도 다시 확인한 뒤 Account의 `RAW_OBJECTS`, `RAW_KEYS`와 lease 반환을
   함께 커밋한다. `RAW_KEYS`는 인계된 로컬 저장 방식의 live DEK 접근 범위다. 공유 KEK와 backup은 각자 수명주기를 따른다.

[격리 PostgreSQL·실제 임시 파일 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_raw_storage_test.go)은
Core flat·Go scoped locator, 다른 파일 보존, 공유·미확인 locator, 작업 집합 누락, 처리 중 lease·locator 변경,
파일 제거 후 증거 저장 복구, 독립 Book 키 증거, 두 체크포인트의 rollback과 재확인을 검증한다.
기존 작업·체크포인트 테이블을 사용하며 [Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)에 연결된다.
외부 키 저장소·Object 버전, 운영 root 인계 및 실제 서비스 E2E는 후속이다. Account 행 제거는 두 체크포인트에
[파생 결과 증거](ACCOUNT_DELETION_DERIVED_RESULTS.md)가 더해졌을 때 진행한다.
