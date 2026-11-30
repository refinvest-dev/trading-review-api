# CreateAccount Go Main 선택과 종료

[ADR-089 기준의 생성 POST](ACCOUNT_CREATION_HTTP_VERIFICATION.md)를 Go Main의 보호된 TLS runtime 조립에 연결했다. 기본 `health-only`와 기존 조회 전용 snapshot에서 생성 라우트는 비활성이다.

- `TRADING_REVIEW_API_MODE=owner-query`의 기존 보호 JSON에서 `accountCreateEnabled`를 기본 false로 읽는다. 선택할 때 정수 `snowflakeNode` 0~1023과 양의 `snowflakeTimeout`을 명시한다. 발급 예산은 요청 예산 이하다. 생성 전용 구성은 `metadataEnabled=false`이며 조회 플래그를 별도로 선택한다.
- `callers[].createAccountAllowed`는 기본 false다. 초기 `core-api`의 명시 허용이 있어야 위임과 현재 권위가 업무 실행으로 연결된다. Core primary에서도 해당 operation 허용이 필요하다.
- 생성과 선택된 조회는 하나의 TLS 서버와 Gate, 권위 클라이언트, 동시 처리 제한을 공유한다. POST와 GET은 각각의 method·profile로 입장한다. 기존 요청을 종료한 뒤 권위 클라이언트와 DB 자원을 닫는 경계를 공유한다.
- [Snowflake 상태 정책](../docs/adr/0006-explicit-snowflake-state-provisioning.md)을 따른다. Main의 생성 조립은 ID를 발급하거나 node를 준비하지 않는다. 준비된 state가 없으면 신규 생성만 일시 실패하고 기존 매핑 재호출은 지속할 수 있다.

구성/부팅 회귀에서 생성 전용 선택·기본 비활성·권한 누락/불일치, 명시 node와 예산 검증, 읽기와 쓰기의 Gate 공유를 검증한다. 제품 readiness와 운영 DB 권한·ID 이력·단일 쓰기 인계는 별도로 수용한다.
