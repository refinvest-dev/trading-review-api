# ImportSession 단건 조회 구현 및 검증

공개 `GetTradingImportSession`의 in-process Query를 만든다. [기존 Use Case](../docs/design/importing-usecases/queries-and-deletion.md#getimportsession)와
[Context ADR-092 초안](https://github.com/refinvest-dev/context/blob/86453e1618c3572decb419cb78857ad3e81cd36f/docs/TRADING_REVIEW_IMPORT_SESSION_READ_POLICY_DRAFT.md)을
기준으로 격리 구현했다. 위임·현재 Member 확인·HTTP 중계는 후속 계약과 구현 범위다.

## 호출과 저장 경계

- [조립](../internal/modules/tradingrecord/import_session_query.go)은 호출자가 현재 Member를 확인했다는 전제에서
  `importsession.Get(ctx, Query{OwnerID, SessionID})`를 반환한다. Application은 canonical 양수 int64를 검사하고 typed
  OwnerID와 Session ID로 Reader를 호출한다. 저장 쿼리는 pin 공급, ID 발급, Compute와 멱등성 키에 의존하지 않는다.
- [공유 projection](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/session_query.go)은
  owner와 Session ID로 실제 Book을 찾아 Account·Book 상태, tombstone, Session, Artifact와 해당 Session의 발행 결과를
  한 SQL statement snapshot에서 읽는다. 별도 선조회로 Book ID를 가져오면 두 스냅샷이 생기므로 한 문장에 묶었다.
  Query에는 소유한 tombstone과 부재·타인 ID를 구분하는 오류가 있다. 결과 불일치나 저장 손상은 별도 오류다.
- Create 뒤 응답은 기존 Member lock을 유지하고 `GetForBook`으로 원 요청 Book 일치를 검사한다.
  두 호출은 `importsession.SessionView`와 PostgreSQL projection을 공유한다. Query는 Create 전용 Member SQL lock을 호출하지 않는다.
  향후 HTTP adapter는 resource lookup 전에 새 GET 위임 profile로 현재 Member를 확인해야 한다.

## 실제 PostgreSQL 검증

- [단건 조회](../internal/modules/tradingrecord/tests/integration/importcreate/session_query_test.go)로 신규 생성 후 조회,
  VALIDATING 및 실패 상태 반영, ID 형식, 부재·타인, 상위 아카이브·Session 삭제 차단, purge 뒤 tombstone과
  side effect 없는 조회를 검증했다. 상태 및 삭제 조건은 다른 DB 연결에서 커밋하고 새 조회로 확인했다.
- [공유 projection](../internal/modules/tradingrecord/tests/integration/importcreate/admission_authority_test.go)으로
  ACCEPTED 상태에서 Create 직후에 쓰는 Reader와 단건 Query의 결과 일치, raw-only 뒤 보존 metadata 및 quality 조회,
  발행 연결 누락 시 무결성 오류를 확인했다. 기존 POST·멱등 복구 테스트도 실행했다.

남은 수용은 실제 Core→Go 권위와 GET, 공개 DTO/cap 검증, 기존 production 자료의 pin·quality·Artifact 호환,
발행·삭제 경합, Core 중계 및 Web 소비 경로다.
