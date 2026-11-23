# Core 현재 authority 구현 연결

상태:2026-11-24 ADR-086의 Core 명시 준비 구현을 Go 후속 계획에 연결한다. Go production verifier/authority·업무 HTTP는 미연결이다.

## Source와 실제 범위

- Core commit: `9af81df9b716749a5135fd8471ce794c07306302`.
- [상세 설계](https://github.com/refinvest-dev/core-api/blob/9af81df9b716749a5135fd8471ce794c07306302/engineering/MEMBER_AUTHORITY_IMPLEMENTATION.md), [실행/미실행 기록](https://github.com/refinvest-dev/core-api/blob/9af81df9b716749a5135fd8471ce794c07306302/engineering/MEMBER_AUTHORITY_VERIFICATION.md).
- [Core verifier](https://github.com/refinvest-dev/core-api/blob/9af81df9b716749a5135fd8471ce794c07306302/auth/adapter/security/src/main/kotlin/com/refinvest/core/auth/adapter/security/authority/NimbusAuthorityDelegationVerifier.kt),
  [primary Reader](https://github.com/refinvest-dev/core-api/blob/9af81df9b716749a5135fd8471ce794c07306302/auth/adapter/persistence/src/main/kotlin/com/refinvest/core/auth/adapter/out/persistence/JdbcMemberAuthorityReader.kt),
  [HTTP chain](https://github.com/refinvest-dev/core-api/blob/9af81df9b716749a5135fd8471ce794c07306302/auth/adapter/web/src/main/kotlin/com/refinvest/core/auth/adapter/web/authority/MemberAuthoritySecurityConfiguration.kt).

Core는 기존 RS256 issuer에 이어 Member access/caller/key/jti 상태와 strict 위임 검증·primary 판정·
service-only HTTP capability를 명시 구현했다. Reader는 외부 Tx를 거절하고 autoCommit/READ_COMMITTED
primary 한 statement snapshot에서 token 시간까지 확인한다. Control Store는 같은 datasource의 실제
write Tx·기본 차단 등록·expected revision CAS·철회 보존을 강제한다. Member role/existence만으로 허용하지 않는다.

HTTP는 port Bean 둘을 명시 제공할 때만 등록한다. production에 그 Bean/secret을 공급하지 않았고
Core proxy/Go route를 활성화하지 않았다. exact path만 service-only chain/CSRF 제외이며 기존 브라우저
쿠키/HS256 흐름은 유지한다. raw owner/header·Authority Result를 Go resource Guard 대신 쓰지 않는다.

## 실제 검증과 한계

Core의 최종 관련50 tests는 Application23/security11·PostgreSQL+Spring HTTP12·module3/producer1이
모두 pass이며 skip0이다. 앞선 기존 browser/application51 tests 성공은 별도 실행 증거다. Core의
aggregate module 경계와 Context 문서72개 일치도 확인했다.

실제 PostgreSQL에서 차단 commit 전후·rollback/CAS·caller/kid/jti 철회·Member FK·schema/version/ready·
token 시간·잘못된 Tx 거절을 검사했다. Spring Security/MVC+SQL은 active full binding/inactive4 fields·
쿠키/잘못된 service 자격·중복/공백 Bearer·strict JSON/크기·no-store/안전 오류와 challenge 부재를 확인했다.
초기 fixture/중복 header 실패는 수정 후 재검증했으며 이전 실패를 성공으로 기록하지 않는다.

DDL은 [명시 candidate](https://github.com/refinvest-dev/core-api/blob/9af81df9b716749a5135fd8471ce794c07306302/auth/adapter/persistence/src/main/resources/sql/member-authority-candidate.sql)이며
기존 Flyway V1~21/history를 변경하거나 운영 DB에 적용하지 않았다. 가입의 같은 Tx 등록/승인된 초기 허용·
legacy backfill·실제 secret/키 공급·제어 권한/감사·TLS/callback 부하·복원과 운영 활성화는 남아 있다.
이번 HTTP는 network/TLS E2E가 아니다. 복제/장애 전환 실환경과 Go owner/parent/Guard까지 검증하지 않았다.

## Go 다음 구현 경계

1. Core의 운영 Member 초기화/제어·키/credential 공급·schema 인계 조건을 확정/검증한다.
2. Go production library/strict parser·신뢰 snapshot·서비스 인증을 실제 소비자 기준으로 준비한다.
3. 원 service identity→서명/profile→현재 Core authority→기존 owner/parent/Guard의 단일 경로를 연결한다.
4. 실제 TLS·Core proxy/Go API·DB path·취소/timeout/trace/error·callback capacity를 검증한다.

이 순서 안의 준비 PR은 나눌 수 있다. 기존 [Kotlin issuer 호환](KOTLIN_DELEGATION_INTEROP.md)과
[19번 transport 실험](../docs/architecture/19-member-authority.md)은 각 범위의 증거이며 새 Core 검증으로
Go production 구현/모든 보안 운영 완료로 승격하지 않는다. runtime readiness와 요청별 authority는
[ADR-0007](../docs/adr/0007-capability-startup-and-activation.md)에 따라 구분한다. 기존 DB/ID·단일 writer·restore gate는 유지한다.
