# Book의 ImportSession 목록 Query 구현과 검증

[Context ADR-093과 공개·내부 계약](https://github.com/refinvest-dev/context/blob/f4481b38ed50ec0ce92a73753ece2a701fa24c7c/docs/TRADING_REVIEW_IMPORT_SESSION_LIST_POLICY.md)에
따라 `listTradingImports`의 in-process Query를 구현했다.

## 호출과 저장 경계

- [모듈 조립](../internal/modules/tradingrecord/import_session_query.go)의 `NewImportSessionList`는
  현재 Member 권위를 확인한 호출자에게 `importsession.List`를 제공한다. [Application](../internal/modules/tradingrecord/internal/application/importing/list_sessions.go)은
  정규화된 Owner·Book ID와 page 0~2,147,483,647, size 1~100을 검증한다.
  offset은 int64로 계산하고, `total`과 페이지 항목 수가 맞지 않으면 무결성 오류로 종료한다.
- [Reader](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/session_list.go)는 READ COMMITTED 단일 SELECT에서
  현재 Account·Book과 tombstone을 확인한다. Book이 없거나 타인 소유면 부재, 같은 owner의 삭제 근거 또는 비활성 부모가 있으면 삭제 상태다.
  같은 owner의 Session tombstone과 삭제 대기는 같은 조건으로 count와 page에서 제외한다.
- 같은 필터를 count와 page에 인라인해 PostgreSQL이 각각 실행 계획을 선택하게 한다.
  `created_at DESC, id DESC`로 정한 페이지 키에만 [단건과 공유하는 전체 projection](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/session_query.go)을 적용한다.
  Artifact와 해당 Session의 발행 Revision까지 같은 SQL 문에서 읽는다. 빈 페이지는 빈 slice와 정확한 count를 반환한다.
  저장 pin·quality 손상이나 ACCEPTED의 발행 링크 누락은 페이지 전체를 무결성 오류로 처리한다.
- 페이지마다 새 스냅샷을 읽으므로 페이지 요청 사이의 생성·삭제는 offset 결과에 영향을 줄 수 있다.
  SQL·decode 오류가 발생하면 부분 결과를 반환하지 않는다.

## PostgreSQL 수용 범위

[격리 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/session_list_test.go)에서 빈 Book, 첫·마지막·범위 밖 페이지,
정렬 동률, int64 ID, 최대 offset, 타인과 부재, 부모 archive와 tombstone, Session tombstone·삭제 대기, 취소와 무결성 오류를 확인했다.
ACCEPTED의 목록 projection은 같은 Session의 단건 조회 결과와 비교했다.

경합 테스트는 격리 schema의 Artifact view에서 조회 SQL을 멈추고, 별도 연결에서 Session 발행·다른 Session 삭제·raw purge를
커밋한다. 진행 중인 조회는 커밋 전 항목·count·Artifact를 함께 반환하고, 새 조회는 커밋 후 항목·count·Revision·raw 상태를 함께
반환한다. 사용자 HTTP 조회의 철회나 실제 삭제 Workflow의 잠금·업무 수명을 시험하는 경로는 아니다.

10,000개 Session fixture에서는 기존 Book 정렬 인덱스 정의를 사용한다. 100개 ACCEPTED Session에 각 512개 issue를 넣어
quality 10,507,400 bytes를 누락 없이 읽었고, offset 9,900에서는 마지막 100개를, 최대 offset에서는 실제 count와 빈 slice를 확인했다.
로컬 PostgreSQL에서 첫 페이지는 약 1.57초, offset 9,900은 약 47ms, 최대 offset은 약 41ms였다.
계측은 in-process Query를 한 번씩 실행한 관측이다. HTTP JSON 전체 bytes, 동시 부하의 heap, Core relay decoder, 운영 데이터의
count/offset 실행 계획과 활성화 timeout은 후속 측정 범위다.

## 후속 연결

목록 전용 delegation과 authority, 내부 GET DTO, Go·Core의 독립 활성화, 중계와 실제 HTTP 수용이 남았다.
100개 전체 DTO를 지원할 수 있는 양쪽 응답 상한과 deadline은 전송·메모리 계측을 근거로 확정한다.
