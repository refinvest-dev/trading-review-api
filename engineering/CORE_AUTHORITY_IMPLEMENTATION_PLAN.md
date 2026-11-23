# Core Authority 구현 인계 계획

상태: Go 이관을 위한 cross-repository 작업 순서. Core 구현이나 새 제품 계약이 아니며 ADR-074는 DRAFT다.
실제 Core 변경은 Core AGENTS/정본 계약과 module 규칙을 따라 별도 PR로 수행한다.

**2026-11-23 갱신:** [ADR-086 적용 지도](../docs/design/owner-query-auth-policy.md)가 두 GET의 보안/authority 정책을 확정했다.
ADR-074 전체는 DRAFT지만 채택한 원칙·TTL/오류/binding을 다시 승인받지 않는다. 아래 원 source 조사와 미구현 범위는 유지한다.

## 현재 소스에서 확인한 차이

조사 기준 Core revision: `272b6b90bb1136ad598ab8eb8f70ec8aa6228c6b`.

| 현재 파일 | 관측 | 필요한 분리 |
|---|---|---|
| auth/adapter/security/.../jwt/JwtAuthenticationTokenIssuer.kt | access/refresh 모두 HS256, access에는 familyId 없음 | 별도 RS256 위임 issuer와 고정 audience/type/key |
| auth/adapter/web/.../config/SecurityConfiguration.kt | cookie 인증 filter와 unsafe method CSRF 적용 | 좁은 authority path만 별도 service-auth chain, browser chain 보존 |
| auth/application/.../logout/LogoutService.kt | refresh family만 revoke | Member 전체 차단·특정 위임 철회와 구분 |
| member/domain/.../Member.kt | ID/role/createdAt | role/existence를 blocked/allowed 상태로 해석하지 않음 |

위 경로의 `...`는 `src/main/kotlin/com/refinvest/core/auth/adapter/security`처럼 각 module의
Kotlin package를 생략한 표시다. 소스는 [Core 고정 revision](https://github.com/refinvest-dev/core-api/tree/272b6b90bb1136ad598ab8eb8f70ec8aa6228c6b)에서 확인한다.
Go가 Member 테이블을 auth DB처럼 직접 조회하는 우회 구현은 만들지 않는다.

## PR 단위와 완료 조건

| 순서 | Core 소유 변경 후보 | 다음 단계로 넘어갈 증거 |
|---|---|---|
| 1 정책/상세 설계 | ADR-086 두 GET 보안 정책 채택 완료. library/strict parsing·지원 key·Core state/초기화·안전 message/HTTP 상한 구체화 | 채택 원칙 재승인 없이 실제 구현 설계·snapshot 전파/차이 검증. runtime 수용은 별도 |
| 2 issuer | [Core 명시 준비·Kotlin→Go 검증](KOTLIN_DELEGATION_INTEROP.md) 완료. 작은 signer Port·별도 RS256·고정 caller/read profile | 실제 Bean/proxy 소비자·키 공급/권위 연결·운영은 남음. 앞선 자체 signer와 실제 Core artifact 증거를 구분 |
| 3 authority state | [Core 명시 구현/실제 SQL](MEMBER_AUTHORITY_CORE_REVIEW.md): 기본 차단·CAS/철회·primary 한 statement Reader·candidate DDL | actual migration/history·회원 초기화/signup/승인 backfill·제어 권한/감사·복원/운영은 미완료 |
| 4 endpoint | [Core strict 판정/전용 chain·MVC+PG](MEMBER_AUTHORITY_CORE_REVIEW.md) 검증. 명시 port Bean 둘로만 준비 | 실제 Bean/credential/TLS 공급·Go production 연결·network/callback capacity·업무 HTTP 활성화는 별도 |
| 5 철회·운영 | Member/caller/kid/jti 제어 경로와 key/secret 공급·회수 | 실제 DB commit 전후 판정, key overlap/revoke, stale replica/cache 우회 방지, 최소 권한·감사·리허설 |
| 6 proxy/연결 | Core proxy의 위임 발급/헤더 재구성, Go 검증→authority→owner query | 실제 TLS/HTTP/DB chain, callback capacity·deadline/cancel/trace/error·scope Guard 확인 |

Member access state의 테이블/enum 이름과 migration 번호를 이 계획에서 미리 확정하지 않는다.
schema 소유권은 Core auth이며 기존 Member FK/회원 가입·탈퇴 흐름과 initialization을 함께 설계한다.
기존 global migration sequence와 실제 대상 catalog/history를 먼저 확인하고 임의 V22 실행이나
baseline/repair를 하지 않는다. Go에는 Member/auth migration을 만들지 않는다.

## Application·Adapter 경계 후보

Core의 domain은 상태·불변식, port는 typed input/result와 작은 외부 capability, application은 검증/판정
순서를 소유한다. security adapter는 RSA/credential/profile, persistence adapter는 단일 primary statement
projection, web adapter는 크기/중복 header/JSON·HTTP error mapping을 소유한다. app은 조립한다.
application이 Spring Security/JWT decoder/JDBC row를 받거나 다른 feature의 concrete service를 호출하지 않는다.
현재 Core application의 transaction 사용 관례와 실제 snapshot 단위는 Core PR에서 검증한다.

서명 검증 전 claim은 권한 근거가 아니다. 검증한 delegation binding과 권위 snapshot의 Member·caller·kid·jti
판정을 함께 사용하고 판정 snapshot 시점에도 token 시간을 확인한다. 모든 권위 상태가 같은 DB인지,
다른 control store를 사용할지에 따라 동등한 판정 단위를 입증해야 한다. 혼합한 cache 값만으로 active를 반환하지 않는다.

Core→Go 대기 중 Core DB Tx/row lock/authority semaphore를 보유하지 않는다. authority handler는 Go나
public proxy를 역호출하지 않는다. 동일 thread/connection pool의 고갈·timeout 증폭은 실제 callback 부하로
시험해야 하며 모듈 import 검사가 이를 대신하지 않는다.

## 반드시 실제로 검증할 시나리오

- Member 차단 commit 전 판정과 commit 후 새 snapshot 판정, Member 부재/권위 row 부재·schema 미준비/DB outage 구분.
- caller/kid/jti 철회 commit, 이전 allow/cache를 쓰지 않음, 새 public key 선배포와 구 key 폐기 순서.
- 브라우저 JWT/쿠키/Compute key로 authority를 호출하면 거절, 전용 POST chain 밖 browser CSRF 회귀 유지.
- Kotlin issuer의 실제 compact JWT를 Go에서 검증, duplicate JSON/alg confusion/키·issuer·actor/time 오류 거절.
- 탈퇴의 block commit→TradingReview 삭제/FK 인계→Member 물리 삭제, 중간 실패 재개. 한 기기 logout으로 Member 전체 차단 금지.
- authority unavailable/취소에서 resource DB query가 시작되지 않음, 기존 owner/parent/tombstone 검증은 허용 뒤 재수행.
- Core callback 동시 부하에서 authority capacity 확보, shutdown join과 finite budget, 내부 auth 오류를 public 401로 그대로 보내지 않음.

지금 Go 실험의 test signer·fixture active 변경·새 trust snapshot 생성은 이 시나리오 중 실제 Core/DB/운영
증거를 대체하지 않는다. DB fixture는 integration 전용 격리 schema를 사용하며 production data/credential은 쓰지 않는다.
E2E 직전에는 integration의 계약 동기화 검사를 먼저 통과해야 한다.

현재 첫 issuer capability와 선택 vector 검증은 [Kotlin 호환 기록](KOTLIN_DELEGATION_INTEROP.md)을 따른다. 아래 원 source의 미구현 서술로 이를 취소하지 않으며 전체 production 인증/운영 완료로 확대하지 않는다.
