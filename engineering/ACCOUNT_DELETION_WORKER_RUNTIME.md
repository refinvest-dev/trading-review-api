# Account 삭제 Worker 실행

`TRADING_REVIEW_WORKER_MODE=account-deletion`은 접수된 Go Account 삭제 요청을 자동 선점해
[`COMPLETED`](ACCOUNT_DELETION_COMPLETION.md)까지 진행한다. 대상은 Analysis·재처리 Run이 없는 범위와
인계된 Core·Go 로컬 저장소다. 기본 Worker 모드는 `standby`다.

## 실행과 재개

- [Account 실행 루프](../internal/workflow/application/deletion/account_cycle.go)는 한 tick에 원 요청 하나를 선점한다.
  단계 전이가 lease를 이어받으면 새 version을 사용한다. 항목·체크포인트가 lease를 반환하면 다음 tick까지 진행을 멈춘다.
- `CANCELLING_JOBS`에서는 원 독립 Book의 완료 증거를 확인하고, 미결 Normalization이나 정리 가능한 임시 사본을
  PostgreSQL에서 직접 찾는다. 완료한 Book을 페이지마다 다시 순회하지 않는다. 개별 대상 확인이 끝난 뒤에만 Account
  `COMPUTE_RUNTIME`과 `TEMPORARY_COPIES`를 확정한다. 독립 Book은 별도 `book-deletion` Worker가 자체 요청으로 처리한다.
- `PURGING_PRIMARY`에서는 내부 Book DB·원본·키 접근·파생 결과의 부재를 확인한 뒤 Account 행과 `PRIMARY_DATA`를 함께
  처리한다. 행이 제거된 요청은 보존된 제어 권한과 lease로 `PURGING_OBJECTS`에 진입하고 기존 완료 판정을 실행한다.
- 의존성이나 미결 파일을 기다릴 때는 기존 next-attempt 규칙과 원 24시간 기한을 따른다. 일반 대기는 실패 횟수를
  소모하지 않는다. 원 기한이 지난 요청은 `FAILED`로 닫고 차단과 증거를 보존한다. 미확정 결과·DB 오류·I/O 중단에서는
  기존 lease가 만료된 뒤 저장된 상태로 재개한다.
- 종료할 때는 실행 중 문맥을 취소하고 loop가 끝난 뒤 Compute·파일·DB 자원을 닫는다. 기동 뒤 정상 tick과 DB probe를
  통과하면 ready 상태가 된다. 오류 로그는 고정 코드만 사용한다.

## 설정과 검증

- [.env.example](../.env.example)의 `TRADING_REVIEW_ACCOUNT_DELETE_*`에 Core·Go raw root, Core workspace·Revision·JVM
  임시 저장소, storage ID와 Compute HTTPS 설정을 지정한다. Compute는 기존 `REFINVEST_INTERNAL_API_KEY`를 사용한다.
  기본 poll은 1초, Compute 요청 제한은 5초, tick 제한은 20초, lease는 1분이다.
  큰 Revision의 정리에는 [`trading_ledger_allocations`의 index 두 개](LEDGER_DELETION_SIZE_VERIFICATION.md#결정)가 먼저 필요하다.
- Account 실행에는 [Record migration 0007](../migrations/tradingrecord/0007_account_deletion_retained_book_scope.sql)을 포함한
  Record·Analysis 삭제 workset과 기존 운영 데이터 인계가 필요하다. 실제 배포 전 Core의 Trading Review writer와 legacy
  파일 writer를 중단하고 인계된 로컬 저장소를 지정해야 한다.
- [Worker Main 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_worker_main_test.go)은 격리 PostgreSQL,
  TLS Compute fixture, 임시 파일을 사용한다. 100개가 넘는 Book의 범위, Compute 중단 뒤 새 lease 재개, 체크포인트 뒤
  재시작 시 중복 Compute 호출 방지, 독립 Book 완료 대기, 원 기한 초과 요청의 실패 확정과 다른 파일 보존을 확인한다.
  [Account 삭제 HTTP](ACCOUNT_DELETION_HTTP_VERIFICATION.md)는 격리 검증했다. Main 등록, Core 중계, 실제 서비스 E2E와
  운영 배포는 후속 범위다.
