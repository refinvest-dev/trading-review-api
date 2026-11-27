# Owner Query 보안 정책 적용

상태: Context ADR-086 적용 설계. Core issuer/authority 명시 준비와 [Go 인증 capability](../../engineering/OWNER_QUERY_ADMISSION_VERIFICATION.md)는 격리 구현/검증했다. [HTTP Handler](owner-query-http.md)도 명시 준비/격리 검증했다. Core proxy/Main·실제 키/회원 초기화·운영 수용은 별도다.
정본은 [고정 Context 정책](https://github.com/refinvest-dev/context/blob/e8bfeadcafac1f03031b12ad2028b8c7a1d57b6f/docs/TRADING_REVIEW_OWNER_QUERY_AUTH_POLICY.md)이며 Go가 제품 계약을 복제 소유하지 않는다.
채택은 사용자의 정책 확정 요청에 근거하며 PR merge/실험 CI에 근거하지 않는다.

## 적용할 경계

ADR-086은 기존 내부 Account·Book metadata 단건 GET 두 개만 허용한다. List/Create·replay·Import·
삭제/재처리·grant·Worker에는 read scope/authority proof를 재사용하지 않는다. Book metadata의 archive는
ADR-083이 정본이며 두 GET의 인증 정책 채택으로 command Guard를 완화하지 않는다.

서비스 credential과 별도 RS256 위임을 모두 검증하고, 검증된 사용자·caller binding으로만 Core의
현재 authority를 조회한다. Go는 owner/parent/현재 삭제 Guard를 별도 검사한다. raw owner/user header,
외부 caller가 만든 Expected, Core Member table 직접 조회로 이 순서를 우회하지 않는다.

```text
HTTP adapter: 입력/인증 header 상한·중복 검사
  → service credential → JWT signature/profile/actor → caller operation 권한
  → Core authority RPC (DB Tx 밖)
  → 검증된 Member identity
  → 기존 consumer query capability → owner/parent/현재 삭제 Guard
  → 명시 response DTO·안전한 오류/trace/no-store
```

실제 HTTP 입력·token profile·authority request/response와 오류 registry는 Context 정본을 따른다.
TTL/leeway/JWT 크기 상한은 확정값이며 runtime config로 임의 완화하지 않는다. 반면 RPC/요청 timeout
수치와 기존 실험의 RSA 상한·key 개수·registry 형식은 정책값으로 승격하지 않는다.

## 책임과 조립

| 소유 위치 | 책임 |
|---|---|
| Core auth | 인증된 사용자 기반 위임 발급, private key, Member/caller/kid/jti 권위 상태/판정·제어 |
| Go security/transport adapter | 신뢰 snapshot·credential/JWT 검증, Core authority transport/binding, 안전 오류 |
| HTTP inbound adapter | 엄격한 입력, 검증된 identity만 전달, DTO·status/code·trace/no-store |
| TradingRecord application/query | 현재 owner·Account→Book 관계·Scope Guard 검사 |
| bootstrap/모듈 composition | 실제 소비자 capability 조립, 자원 수명·설정 전달 |

JWT·Spring/HTTP 객체·SDK handle을 Domain/Application/모듈 간 업무 contract로 전달하지 않는다. raw 자격은 명시 ingress Request에서만 받고 다른 모듈의 업무 권한으로 전달하지 않는다. concrete package는
실제 소비자를 구현할 때 정하며 빈 security/authority 패키지를 선제 생성하지 않는다. provider/HTTP
client를 전역 singleton으로 숨기지 않고 명시 조립한다. 공유 검증 snapshot은 immutable로 다루고
reload 실패·retired credential·issuer/kid 불일치는 허용 경로로 fallback하지 않는다.

authority 호출은 업무 Tx 밖에 있고 Runner/Store를 필요로 하지 않는다. authority 거절/장애 시
resource query를 시작하지 않으며 allow를 캐시하거나 checkedAt/policyRevision을 lease로 저장하지 않는다.
Go admission과 Core의 snapshot은 하나의 분산 Tx가 아니다. 이미 허용한 bounded read의 반환까지
전역 즉시 철회한다고 주장하지 않는다.

## 기존 실험과 production의 차이

[19번](../architecture/19-member-authority.md)의 TLS client와 [20번](../architecture/20-delegation-ingress.md)의
RSA/parser 실험은 각 보고서의 격리 증거다. ADR-086 채택으로 experiments를 production에서 import하거나
자체 parser를 보안 검토 완료 구현으로 승격하지 않는다. 실제 JWT library/strict decoder·지원 RSA 범위와
HTTP header/body 제한·CPU/동시성 admission은 구현 전 상세 설계로 확정한다.

현재 Core 브라우저 issuer는 HS256이고 access에는 familyId가 없으며 logout은 refresh family만 철회한다.
Member role/existence를 접근 허용 상태로 해석하지 않는다. Core state/schema·신규 가입/기존 회원 초기화,
primary 판정·제어/감사 경로는 [Core 작업 계획](../../engineering/CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)에서 구체화한다.
Go에는 Core auth migration을 만들지 않는다.

## 오류와 수명

두 GET의 내부 인증 401/서비스 권한403은 Core에서 public502로 변환한다. Member 거절403과 authority
장애503을 구분하고 내부 challenge/token/credential·raw 원인을 공개하지 않는다. 재처리의 원문 중계
규칙을 전역 교체하는 정책이 아니다. Go/authority 오류는 Context registry에 맞춰 명시 변환한다.

authority와 request budget은 upstream의 남은 시간과 local 중 짧은 쪽을 따른다. authority에 무조건
retry하지 않는다. Core proxy가 DB Tx/lock·authority 처리 자원을 잡고 Go를 기다리거나 authority가
Go를 다시 호출하는 순환을 금지한다. 실제 callback의 pool/동시성·부하/장애 수용은 별도다.

runtime readiness는 [ADR-0007](../adr/0007-capability-startup-and-activation.md)의 준비/DB 기술 검사이며
매 probe에 사용자 authority를 호출하지 않는다. 요청마다 인증·authority·owner/Guard를 확인하는 정책과
모순되지 않는다. startup에서 신뢰 설정/필수 capability 준비가 실패하면 업무 활성화를 거절한다.
브라우저 abort와 이미 접수된 Run의 명시 취소를 구분하며 Worker에 사용자 JWT를 영속화하지 않는다.

## 다음 구현 순서와 gate

1. Core 전용 issuer의 명시 준비와 선택한 Kotlin→Go vector·기존 브라우저 회귀는 [첫 구현/검증](../../engineering/KOTLIN_DELEGATION_INTEROP.md)했다. 명시 proxy·서비스 fixture와 후속 Core Boot 조립·일반 Main/fleet을 수용했으며 실제 키 공급/운영 소비자는 남아 있다.
2. Core의 state/CAS·primary 판정·service-only endpoint는 [명시 구현/격리 SQL·MVC 검증](../../engineering/MEMBER_AUTHORITY_CORE_REVIEW.md)했다. actual migration·signup/승인 초기화/backfill·제어/키 공급과 활성화는 남아 있다.
3. 키/credential 공급·교체/철회·reload 실패와 차단 commit 전후의 실제 판정 검증.
4. Go production verifier/authority adapter와 현재 DB Guard까지의 명시 capability는 [설계/소유권](owner-query-admission.md)·[실제 검증](../../engineering/OWNER_QUERY_ADMISSION_VERIFICATION.md) 범위로 구현했다. 두 GET의 [HTTP 경계](owner-query-http.md)·[실제 검증](../../engineering/OWNER_QUERY_HTTP_VERIFICATION.md)은 명시 Handler까지다. 후속 [Go 명시 TLS Main·Core proxy/실제 서비스 fixture](../../engineering/OWNER_QUERY_RUNTIME_VERIFICATION.md)를 수용했다. 후속 일반 Core Main/fleet 증거는 아래6번을 따른다.
5. 계약 sync 후 실제 TLS/HTTP→authority→Go DB owner/parent/Guard·timeout/cancel·오류/trace는 서비스 fixture 11개에서 수용했다. 제한된 동시 callback을 운영 부하 수용으로 확대하지 않는다.
6. [Core 일반 Main16개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_MAIN_VERIFICATION.md)·[snapshot 교체/fleet13개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_ROTATION_VERIFICATION.md)를 후속 격리 수용했다. 같은 build의 trust 구성 세대 검증이며 실제 secret/회원/DB/단일 writer/운영 인계는 별도다. [Go 검증 기록](../../engineering/OWNER_QUERY_RUNTIME_VERIFICATION.md)의 시점별 범위를 따른다.

이 순서 안의 세부 PR은 분리할 수 있다. 업무 route 활성화 전 선택한 두 GET의 증거와 기존 DB history/ID·
단일 writer/복원 gate를 충족해야 한다. unrelated 모듈 전체 완성을 요구하거나 문서 채택을 재승인하지 않는다.
검증 기록은 [정책 리뷰](../../engineering/OWNER_QUERY_AUTH_POLICY_REVIEW.md)를 따른다.
