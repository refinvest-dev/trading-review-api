# Book 삭제의 Revision 파일과 Core 레거시 spool

Book 삭제 접수에서 확정한 Revision의 로컬 사본과 인계받은 Core의 정규화 결과 spool을
한 번에 한 작업씩 확인한다. 취소 단계의 lease 아래 Revision 행을 먼저 처리하고, 남은 Revision
행이 없으면 해당 요청의 spool 증거를 확인한다.

| 경계 | 확인과 저장 |
| --- | --- |
| 계획 Tx | Account → Book → 삭제 요청 잠금 순서로 현재 lease·version·tombstone을 확인한다. 캡처된 Revision UUID가 현재 Book과 원 작업 집합의 Session에 속하는지 검증한다. |
| Tx 밖 Revision 정리 | 기존 Core `REVISION:<uuid>` workspace에 marker를 쓰고 동일 파일 잠금을 얻는다. workspace와 RIA2 디렉터리의 `ledgerRevisionContent`, `reconciliationManifest`, `.building-*.tmp` 파일을 제한된 배치로 처리한다. 미확인 파일이 남으면 대기한다. 빈 디렉터리를 제거하고 두 경로의 실제 부재를 확인한다. |
| Tx 밖 spool 확인 | 인계 목록의 모든 JVM temp root에서 `refinvest-trading-result-spool`이 없거나 비어 있는지 확인한다. 파일이 있으면 귀속을 알 수 없으므로 보존하고 대기한다. 등록한 부모 root를 읽을 수 없거나 교체된 경우 오류로 처리한다. |
| 저장 Tx | 계획과 동일한 작업, 현재 lease·version·tombstone·기한을 재검증한다. Revision 행의 `verified_at` 또는 작업 집합의 `legacy_copies_verified_at`을 lease 반환과 함께 저장한다. 정상 대기는 실패 횟수를 유지하고 5초 뒤 재시도를 예약한다. |

배포된 Core는 Raw 저장소의 공유 workspace를 Revision 파일에도 주입한다. Go 준비 옵션은
실제 공유 workspace와 RIA2 root를 따로 받아 해당 mount를 사용한다. [Core의 Revision 파일 저장소](https://github.com/refinvest-dev/core-api/blob/7962cf55f59f5f45248db2aeb73654c96066e7ca/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalTradingAnalyticsArtifactStore.kt)

Core의 레거시 spool writer는 Book별 marker를 사용하지 않는다. spool 증거는 이전 다운로드
프로세스가 종료되고 인계 목록에 모든 기존 temp mount가 포함된 경우에만 유효하다. 목록은 명시적으로
준비하며, 임의의 시스템 temp 디렉터리나 파일 수명만으로 확인하지 않는다. [Core의 레거시 결과 spool](https://github.com/refinvest-dev/core-api/blob/7962cf55f59f5f45248db2aeb73654c96066e7ca/tradingreview/adapter/compute/src/main/kotlin/com/refinvest/core/tradingreview/adapter/compute/NormalizationResultSpool.kt)

격리 PostgreSQL에서 Revision·spool 증거를 차례로 저장하고, 다른 Revision·미확인 파일·
공용 spool 파일을 보존하는 것을 확인했다. 외부 Book에 속한 Revision, 저장 전 lease 만료,
spool 증거 저장 실패 시의 rollback을 검증했다. 파일 테스트는 Core 잠금 경합과 비어 있는 인계 목록,
잘못된 spool 경로를 검증한다.
[PostgreSQL 통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/legacy_copy_test.go)

증거 범위는 준비한 Core 로컬 사본까지다. [TEMPORARY_COPIES 집계](BOOK_DELETION_TEMPORARY_COPIES_CHECKPOINT.md)는
Book 작업 집합의 다른 부재 증거를 함께 확인한다. DB Revision과 `DERIVED_RESULTS` 완료,
실운영 mount와 writer 인계, Worker Main 스케줄링은 후속이다.
