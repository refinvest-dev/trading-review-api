# CreateAccount 회원 권한과 트랜잭션 검증

[Context ADR-089](https://github.com/refinvest-dev/context/blob/a736f4841b68305dee16600fb44e8458c3cf3e26/docs/TRADING_REVIEW_CREATE_ACCOUNT_POLICY.md#ca-p02-회원-차단과-commit)의 Member 차단과 생성·재호출 순서를 기존 Go [CreateAccount](ACCOUNT_CREATION_VERIFICATION.md)에 연결했다. Tx 소유권과 수명은 [ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md)을 따른다.

## 적용 범위

1. 신뢰된 권위 callback이 요청의 owner를 확인하고 양수 `policyRevision`을 준다. 이 호출과 신규 ID 발급은 업무 트랜잭션 밖에서 실행한다.
2. [Application](../internal/modules/tradingrecord/internal/application/account/create.go)은 두 업무 트랜잭션 각각에서 `LockOwnerAuthority`를 가장 먼저 실행한다. 첫 트랜잭션은 권한 행 → 원 멱등 매핑 → 기존 Account/Tombstone으로 진입한다. 매핑이 없으면 advisory 조회를 종료하고, ID를 받은 뒤 두 번째 트랜잭션에서 권한 행 → 멱등 claim → Account Insert 또는 기존 Account 순서로 실행한다.
3. [저장 adapter](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/account/authority.go)는 같은 READ COMMITTED scope로 Auth 잠금 함수를 호출한다. Core 차단·재허용 CAS와 같은 행에서 경합하며, lock은 매핑/Account 업무 처리의 commit 또는 rollback까지 유지한다. 차단은 `ErrAuthorityDenied`다. 달라진 허용 revision·누락·권한 상태를 확인할 수 없는 SQL 오류는 `ErrAuthorityUnavailable`이다. 같은 요청에서 권위를 다시 조회하거나 자동으로 쓰기를 재시도하지 않는다.

Auth가 `auth_member_access`와 잠금 함수를 소유한다. Go의 [PG fixture](../internal/modules/tradingrecord/tests/integration/accountcreate/testdata/member-authority-account-create-candidate.sql)는 Core의 후보 SQL 사본이며 isolated schema에서만 사용한다. 같은 Auth 관계에 접근하는지, Go 역할에 함수 실행만 열려 있는지, 기존 Auth와 신규 업무 writer가 정해진 순서를 지키는지는 실제 배포 환경에서 확인한다.

## 실제 PostgreSQL 검증

[권한 경합 테스트](../internal/modules/tradingrecord/tests/integration/accountcreate/authority_test.go)는 격리된 `refinvest_integration` schema에서 별도 backend와 `pg_blocking_pids`를 사용한다.

- 권한 차단 commit 후 재호출은 기존 ID를 반환하지 않는다. 조회의 miss 뒤 차단되거나 차단·재허용된 경우에는 Account와 매핑이 생기지 않는다.
- 생성 또는 재호출이 먼저 잠갔을 때 Core와 동일한 CAS의 실제 대기를 관측했다. Go 트랜잭션이 끝나면 차단이 진행되고 다음 요청부터 거부한다.
- 권한 행/함수 부재와 DB lock timeout은 성공이나 ID 발급으로 이어지지 않는다.
- 권한 테스트는 함수 기본 실행 권한의 차단과 Auth 테이블 직접 조회·변경 권한 없는 역할의 함수 실행을 확인한다.

업무 경로의 커밋 응답 유실과 같은 키 복구는 [후속 검증](ACCOUNT_CREATION_UNKNOWN_RECOVERY_VERIFICATION.md)을 따른다.
실제 Core 위임/authority HTTP, 신규 POST·DTO와 오류 매핑, 운영 DB의 전체 writer·role·schema 수용, 단일 writer 인계가 남아 있다.
