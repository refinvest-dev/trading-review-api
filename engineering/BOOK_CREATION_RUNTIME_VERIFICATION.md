# CreateBook Go Main 선택과 종료

[ADR-090의 Book 생성 POST](BOOK_CREATION_HTTP_VERIFICATION.md)를 일반 Go API의 보호된 TLS 조립에 연결한다. 기본 `health-only`와 기존 owner-query snapshot에서는 Book 생성이 꺼져 있다.

## 선택과 권한

- `TRADING_REVIEW_API_MODE=owner-query`의 보호 JSON에서 `bookCreateEnabled=true`를 명시한다. Book 생성만 열려면 `metadataEnabled=false`로 설정하고 목록과 Account 생성 선택은 생략한다.
- `callers[].createBookAllowed`는 기본 false다. 등록된 `core-api`에만 부여할 수 있다. Book 생성 선택이 꺼진 구성에 이 권한을 주면 시작에 실패한다. 활성 요청은 Book 전용 위임 profile과 Core 현 권위를 거친다.
- Account 또는 Book 생성을 선택하면 정수 `snowflakeNode` 0~1023과 양의 `snowflakeTimeout`을 명시한다. 두 생성을 함께 열면 같은 노드의 영속 allocator를 공유한다. 노드 행은 별도 프로비저닝 대상이다.

## 실행과 검증

- Book 목록 GET과 Book 생성 POST는 같은 리소스 경로의 method를 구분해 각자의 admission으로 보낸다. 선택된 기능은 하나의 TLS listener, Gate, 권위 클라이언트와 동시 처리 한도를 공유한다.
- [Main 조립 테스트](../internal/bootstrap/book_create_runtime_test.go)는 기본 비활성, 엄격한 설정, 권한 및 scope 혼용 거절, Book 단독 선택을 검사한다. Book POST가 Gate를 점유하는 동안 Account 생성과 Book 목록이 같은 한도를 따른다.
- 종료는 [기존 Main 수명](OWNER_QUERY_RUNTIME_VERIFICATION.md)에 따라 요청 접수를 중단하고 진행 중인 사용자를 기다린 뒤 권위 클라이언트와 DB pool을 정리한다. 운영 전에는 Core authority operation과 Auth 잠금 함수, 같은 primary 및 DB role, ID 노드와 기존 쓰기 주체의 이관을 확인한다.
