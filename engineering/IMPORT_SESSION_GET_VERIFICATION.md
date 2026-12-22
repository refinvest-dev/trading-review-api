# ImportSession 단건 GET 구현 및 검증

[Context ADR-092](https://github.com/refinvest-dev/context/blob/ed73a7b13efef47754694da76a4f463847f46630/docs/TRADING_REVIEW_IMPORT_SESSION_READ_POLICY.md)의
Go 내부 GET `/internal/trading-review/v1/import-sessions/{sessionId}`를 구현했다.

## 요청 경로와 활성화

- [Go HTTP handler](../internal/modules/tradingrecord/importing/internal/adapter/http/importsession/get.go)는 TLS에서 서비스 자격과
  `refinvest:trading-review:import:v1` / `trading-review:import:session:read`의 정확한 위임을 요구한다.
  단건 권한을 확인한 caller만 현재 Member 권위를 호출한다. 원 토큰·checkId의 결속 확인 뒤 주체를
  [독립 Query](IMPORT_SESSION_QUERY_VERIFICATION.md)에 전달한다. Member 권위 I/O는 조회 트랜잭션 전에 끝난다.
- 입력은 canonical 양수 int64의 Session ID다. query/body, 다중 경로 segment, percent escape, 비표준 ID는 거절한다.
  응답은 생성 POST와 mapper를 공유한다. POST는 Book ID와 일치하는 응답을 201로, GET은 Session ID와 일치하는 응답을
  200으로 반환한다. 오류에는 safe code·trace·retryable을 넣는다. 응답에 `Cache-Control: no-store`를 적용한다.
- Go Main의 `TRADING_REVIEW_API_MODE=owner-query` 보호 JSON에서 `importSessionGetEnabled=true`를 명시한다.
  해당 기능만 선택할 때 `metadataEnabled=false`로 설정한다. `core-api` caller에
  `getImportSessionAllowed=true`를 주며 나머지 caller의 권한은 각 선택에 따른다.
  기본 health-only, 기존 보호 JSON, Worker 설정에서는 이 GET이 비활성이다. GET만 선택하면 생성 pin 공급과 Snowflake 설정이 필요 없다.
  선택된 다른 route와 admission Gate·authority HTTP client·요청 수명 및 종료를 공유한다.

## 실행 증거와 후속

[테스트](../internal/modules/tradingrecord/tests/integration/importcreate/session_get_http_test.go)는 TLS 요청과 PostgreSQL 격리 schema,
별도 TLS Member authority fixture로 다음을 검증한다.

- 생성·단건 GET의 토큰 교차 거절, 미지원 범용 read scope 거절, 결속 불일치 및 Member 거절 시 PostgreSQL 미호출
- 양수 int64 범위·비정규 ID·query/body 입력 거절, trace와 no-store 오류 응답
- 생성 직후 201과 GET 200의 동일 DTO, VALIDATING 반영, 타인 404, 소유한 삭제 410과 타인 404
- 단건 Main 기본 비활성·caller 권한·생성 설정 없는 기동, 권위 하위 timeout 503과 전체 요청 timeout 504

실제 Core issuer/Member authority 등록과 권한 수용, Core 공개 relay·E2E, 기존 저장 자료 호환과 응답 cap 검증은 후속이다.
