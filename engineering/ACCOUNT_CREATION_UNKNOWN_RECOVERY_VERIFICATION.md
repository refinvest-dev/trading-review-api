# CreateAccount 커밋 응답 유실과 같은 키 복구

[Context ADR-089](https://github.com/refinvest-dev/context/blob/a736f4841b68305dee16600fb44e8458c3cf3e26/docs/TRADING_REVIEW_CREATE_ACCOUNT_POLICY.md#ca-p03-키-재호출과-결과-미확정)의 복구 규칙을 [Account 생성 조립](../internal/modules/tradingrecord/account/create.go), Application, PostgreSQL Store와 Runner까지 실행해 검증했다. [회원 권한 잠금 검증](ACCOUNT_CREATION_AUTHORITY_VERIFICATION.md)에 이은 격리 검증이다.

## 장애 주입과 확인 결과

[CreateAccount PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/accountcreate/commit_recovery_test.go)는 실제 업무 트랜잭션의 마지막 `COMMIT`에 [공유 테스트 전용 전송 장애 도구](../internal/testsupport/postgres/commit_wire.go)를 연결한다. Import 검증에서 사용하던 전송 장애를 공용 테스트 지원으로 옮겼다. 도구는 별도 소켓에서 plaintext·simple query protocol을 사용하고 loopback `refinvest_integration`으로 제한한다.

| PostgreSQL에서 발생한 일 | 같은 키로 재시도한 결과 |
| --- | --- |
| `COMMIT`은 전송됐고 서버는 성공 태그와 idle 응답을 보냈다. 첫 요청에서 응답을 숨겼다. | 기존 Account ID와 저장 metadata를 반환하며 ID 발급을 다시 호출하지 않았다. 같은 키의 다른 입력은 충돌했고, 이후 차단된 회원은 기존 결과를 받을 수 없었다. |
| 실제 소켓을 닫아 `COMMIT`을 서버에 보내지 않았다. | 먼저 남은 Account/매핑이 없음을 확인했다. 같은 키로 한 번 생성한 뒤, 반복 요청은 같은 ID와 매핑을 재사용했다. |
| `COMMIT` 전송 뒤 응답을 끊었고 서버는 테스트 전용 지연 지점에서 커밋할 수 있는 상태로 남아 있었다. | 다른 세션에서 Account와 매핑이 보이지 않는 시점에도, 같은 키의 INSERT는 이전 트랜잭션의 unique key에서 대기했다. 서버의 커밋을 풀자 원 ID를 반환했고 새 레코드가 생기지 않았다. |

세 경우 모두 첫 호출은 `ErrOutcomeUnknown`과 빈 결과를 반환했다. 진행 중 커밋 시험은 `pg_blocking_pids`로 이전 커밋과 재시도 양쪽의 대기를 실제로 확인했다. 같은 키의 사전 조회가 비어 있으면 기존 경로가 ID 후보를 발급할 수 있다. 최종 claim에서 이전 커밋이 확인되면 그 후보는 쓰이지 않고 기존 Account를 반환한다.

테스트에서 권위 응답과 새 ID는 제어된 값을 공급했다. 회원 권한 재검사와 멱등 매핑, Account 행 저장은 실제 PostgreSQL에서 실행했다. [후속 Go HTTP 검증](ACCOUNT_CREATION_HTTP_VERIFICATION.md)에서 `503 CREATE_ACCOUNT_OUTCOME_UNKNOWN`과 같은 키 재호출을 확인했다. Core의 실제 인증·중계 수용은 별도다.
