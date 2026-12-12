# Account 삭제에서 독립 Book 완료 증거 검증

[Account Worker 계획](ACCOUNT_DELETION_WORKER_PLANNING.md)의 `PROOF_REQUIRED` 항목은
`VerifyBookDependency`가 처리한다. Account와 독립 Book의 원 요청 관계, owner, 각 scope의 generation,
Book terminal receipt의 version과 완료 시각을 결속한다.

1. 공유 Account 제어 행 → Account → 원 Account 요청 → 독립 Book 요청 순으로 잠근다.
   원 Account의 현재 lease·phase·version과 독립 Book의 원 관계·tombstone을 확인한다.
2. Record는 독립 Book의 여섯 체크포인트와 검증 시각, 유지된 Normalization·사본·원본 작업 증거,
   현재 Record 데이터·locator·grant·미결 업로드 및 재처리 행의 부재를 다시 확인한다.
3. Analysis는 현재 지원 범위인 Run 0개의 원 inventory와 Run 식별자 및 정리 항목의 부재를 확인한다.
   두 검증이 끝난 뒤에도 Account lease가 유효한 경우에만
   [Record 검증 기록](../migrations/tradingrecord/0005_account_book_dependency_proofs.sql)을 같은 Tx에 저장한다.

원 Record·Compute·Storage 부재 기록은 Book 요청에 보존된다. 검증은 그 증거와 현재 PostgreSQL 상태를 대조하고
Account 쪽에는 해당 receipt에 대한 검증 행만 추가한다.
복구 대상, 새 Account 내부 Book, Analysis·재처리 Run이 있어 범위 증거가 준비되지 않은 Book은 계속 정리 대상으로 남는다.

같은 Account 작업과 정확한 Book receipt로 검증을 다시 실행하면 원 검증 시각을 반환한다. 기록이 있더라도 증거를
재확인하며, 원 Book version·generation 또는 완료 시각이 바뀌면 다른 receipt의 기록으로 덮어쓰지 않는다.
계획의 `ProofRecorded`는 현재 receipt와 결속된 검증 기록을 표시한다. 이후 Account purge·완료는 같은 증거를 재확인해야 한다.

[PostgreSQL 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_book_dependency_test.go)은
기존 Book Worker가 완료한 실제 DB receipt, 정상 대기, 현재 lease 위반, checkpoint·Compute 증거 누락,
다른 대상의 locator 재사용, Analysis·재처리 불일치와 검증 COMMIT 응답 유실을 다룬다.
외부 부재는 Book 쪽에서 캡처한 테스트 증거를 사용한다. 적용에는 Record `0005`가 필요하다.
