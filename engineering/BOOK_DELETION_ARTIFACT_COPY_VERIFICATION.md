# Book 삭제의 Raw 슬롯과 Artifact 임시 사본 정리

Book 삭제 접수에서 기록한 `RAW_SLOT`과 `ARTIFACT` 행을 한 번에 하나씩 처리한다.
Core Raw 저장소의 `RAW:<sessionId>:<role>`, `ARTIFACT:<artifactId>` 경로와 기존 파일 잠금을 사용한다.
제품 수명 정책은 원본 Object, 임시 사본, key 접근 제거를 각각 요구한다. [Trading 데이터 수명 정책](https://github.com/refinvest-dev/context/blob/faf0b2dd93c3bec46f6e939c6ef94e6f4354e7dc/docs/TRADING_DATA_LIFECYCLE.md)

| 경계 | 확인과 저장 |
| --- | --- |
| 계획 Tx | Account → Book → 삭제 요청 순으로 잠근다. 현재 lease·version·tombstone, 고정 작업 집합, Session·Artifact의 소유권과 역할, 접수 시 고정한 Object locator를 확인한다. `SESSION` 증거와 Go 후보 부재를 확인한 뒤 Raw 슬롯을 처리한다. `ARTIFACT`는 같은 역할의 `RAW_SLOT` 증거를 확인한 뒤 처리한다. |
| Tx 밖 파일 정리 | 기존 Core 호환 잠금과 삭제 marker로 해당 작업공간과 `<UUID>.publishing`을 정리한다. 별도 레거시 staging과 같은 범위의 Go Object 경로도 확인한다. |
| 원본과 미확인 파일 | 잡힌 locator와 일치하는 원본은 전용 `RAW_OBJECTS` 작업까지 보존한다. 다른 Artifact가 작업공간이나 발행 중 파일을 현재 참조하면 파일에 접근하기 전에 중단한다. 출처가 미확인인 일반 파일이나 서로 다른 두 mount에 있는 같은 locator는 보존하고 5초 뒤 재실행한다. 같은 mount에 있는 한 원본은 한 번만 센다. |
| 저장 Tx | I/O 뒤 현재 lease·version·tombstone, 역할과 locator, 선행 증거, 후보 부재를 다시 확인한다. 정확한 종류·ID·역할 행의 `verified_at`과 lease 반환을 함께 커밋한다. |

Core는 object namespace 전체를 정리하던 코드와 개별 Object 작업을 모두 갖고 있다.
Go는 파일이 채택된 원본인지 확인하고 원본 작업에 그대로 인계한다. [Core Raw 저장소](https://github.com/refinvest-dev/core-api/blob/7962cf55f59f5f45248db2aeb73654c96066e7ca/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalEncryptedRawArtifactStorage.kt)

격리 PostgreSQL과 임시 파일로 선행 증거 대기, 사본별 부재 저장, 별도 mount 중복과 공유 mount,
원본과 미확인 파일 보존, 참조된 작업공간 차단, 파일 정리 이후 locator 변경 시 증거 거절을 검증했다.
파일 Adapter 테스트에서 활성 잠금이 발행 중 파일 정리를 막는 것도 확인했다.
[PostgreSQL 통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/artifact_copy_test.go) ·
[Core 잠금 호환 테스트](../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/artifact_copies_test.go)

운영 적용에는 기존 업로드 프로세스 drain, 실제 mount와 권한, 큰 작업 집합의 SQL 비용 검증이 필요하다.
`TEMPORARY_COPIES` 확정에는 [Revision과 Core 레거시 spool](BOOK_DELETION_REVISION_SPOOL_VERIFICATION.md)의
증거도 필요하다.
원본 Object·key purge 및 운영 Worker 연결은 후속이다.
