# Book 삭제의 TEMPORARY_COPIES 체크포인트

`VerifyTemporaryCopies`는 Go에서 접수한 원 Book 삭제의 기존 항목 증거를 검증한다.
아직 Book과 원 scope 행이 남아 있는 `CANCELLING_JOBS`에서 Account → Book → 삭제 요청을 잠그고
현재 lease와 취소 단계, 원 요청에 연결된 tombstone을 확인한다.

| 확인 범위 | 판정 |
| --- | --- |
| 원 작업 집합 | Session·Artifact·Revision의 접수 시 개수와 실제 행을 대조한다. 정규화 Run·attempt의 식별자와 원 generation도 확인한다. copy 대상은 접수와 같은 식으로 `SESSION`·`RAW_SLOT`·`ARTIFACT`·`RUN`을 재구성해 같은 집합인지 확인한다. |
| 부재 증거 | copy·Revision·정규화 attempt와 레거시 spool에 모두 유효한 `verified_at`이 필요하다. Scope 내 Go 업로드 후보가 남아 있으면 보류한다. |
| 모듈과 하위 삭제 | Analysis·재처리 사본 증거를 소비하는 경로가 생길 때까지 해당 Run을 캡처한 요청은 보류한다. 하위 삭제의 원 범위를 확인하고 완료 상태와 필수 체크포인트를 함께 확인한다. 귀속을 알 수 없는 미완료 하위 요청과 아직 수용 경로가 없는 remediation은 보류한다. |
| 저장과 재개 | 처음 확정할 때 해당 component 한 행과 lease 반환을 같은 Tx에 저장한다. 증거가 덜 모였거나 이미 유효한 체크포인트가 있으면 현재 lease로 다른 작업을 이어갈 수 있다. 누락되거나 일치하지 않는 작업 집합과 잘못된 증거 시각은 정합성 오류로 처리한다. |

하위 요청의 완료 여부는 의존성 확인에 사용한다. Book 자신의 항목 부재 증거도 모두 충족해야 한다.
Core가 copy·Revision·레거시 spool을 집계하는 조건과 대응한다.
[Core의 기존 집계](https://github.com/refinvest-dev/core-api/blob/7962cf55f59f5f45248db2aeb73654c96066e7ca/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingDeletionWorkStore.kt)

격리 PostgreSQL에서 완료 후 재선점과 재호출, 집합 누락과 다른 Revision 대체, 미래 시각,
하위 삭제 및 Go 업로드 후보 보류, lease 만료 경합, 체크포인트 쓰기 실패 시의 lease rollback을 검증한다.
[PostgreSQL 통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/temporary_copies_test.go)

집계 후에도 요청은 `CANCELLING_JOBS`다. [별도의 COMPUTE_RUNTIME 집계](BOOK_DELETION_COMPUTE_RUNTIME_CHECKPOINT.md)는
정규화 부재 증거를 확인한다. [PURGING_PRIMARY 진입](BOOK_DELETION_PRIMARY_PURGE_ENTRY.md)은
두 체크포인트를 사용한다. 운영 Worker 스케줄링 및 기존 저장소 인계는 후속이다.
