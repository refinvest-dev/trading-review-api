# Core Kotlin 위임 발급기 호환 검증

상태: 2026-11-23 ADR-086 첫 issuer 구현의 선택 vector 호환 검증. Go production 인증·현재 authority/HTTP는 미연결이다.
정책은 [Owner Query 적용 지도](../docs/design/owner-query-auth-policy.md)를 따른다.

## 실제 producer와 fixture

[Core producer](https://github.com/refinvest-dev/core-api/blob/c91a466a1c485563b6b770a9d72c7b572caf0b9a/app/src/test/kotlin/com/refinvest/OwnerQueryDelegationInteropTest.kt)와 [Core 발급기/검증 기록](https://github.com/refinvest-dev/core-api/blob/c91a466a1c485563b6b770a9d72c7b572caf0b9a/engineering/OWNER_QUERY_DELEGATION_VERIFICATION.md)을 기준으로 한다.
Core commit은 `c91a466a1c485563b6b770a9d72c7b572caf0b9a`이며 [source manifest](../experiments/memberauthority/testdata/KOTLIN_ISSUER_SOURCE.json)에
producer path/hash와 export hash를 기록했다. producer는 실제 Application/RS256 signer를 조립한다.

private key는 Core test 메모리에서만 생성하며 Go로 전달/커밋하지 않는다. 고정 JSON에는 public n/e/kid,
.invalid issuer·가상 Member·고정 과거 시각의 testOnly token/negative case만 있다. 실제 사용자/credential이 아니다.
기존 Context synthetic authority fixture와 CONTEXT_SOURCE.json은 그대로이며 신규 Kotlin fixture의 출처와 혼합하지 않는다.

## 결과

| 검사 | 실제 결과 |
|---|---|
| Core 초기 실행 | Application/security/producer·기존 auth/browser 회귀·auth boundary 총81 tests 통과 |
| Core metadata/가독성 정리 후 | 관련27 tests 재검증 통과. 이전51 browser/3 boundary 증거와 구분 |
| Go 고정 공개 fixture | 18 cases: 정상4·거절14 통과 |
| Go 새 Core artifact 직접 입력 | 별도18 cases: 정상4·거절14 통과 |
| Go Test/subtest event | interop39 pass, fail/skip0. 36 case와 wrapper3을 합한 값 |
| Go architecture / vet | 31 tests 통과, 관련 experiment/architecture vet 통과 |

[새 테스트](../experiments/memberauthority/kotlin_interop_test.go)는 public 2048/4096 RSA key로 실제 Kotlin
서명을 검증한다. 큰 Member ID(2^53 초과/max int64), 고정 scalar audience·actor/scope/시각과
authority에 전달한 원 token/identity를 비교한다. 허용4는 큰 ID 두 개·4096key·exp+4 경계다.
거절14는 만료 exp+5/미래 iat·wrong issuer/kid/audience/type/actor·audience array·extra role/header,
payload/signature 변조·duplicate subject·HS256이다. 거절한 token은 authority stub 호출0회를 확인했다.

고정 fixture의 CI 성공은 그 CI가 Kotlin을 재실행했다는 뜻이 아니다. 이번 로컬 검증은 새 Core
producer artifact를 명시 입력해 별도로 실행했다. key를 재생성하면 byte/hash가 바뀌므로 재생성한
fixture를 갱신할 때 source manifest와 실제 호환 결과도 함께 갱신한다.

## 재현

Core 작업 트리에서 아래 명령으로 producer를 실행한다.

```powershell
.\gradlew.bat :app:test --tests 'com.refinvest.OwnerQueryDelegationInteropTest' --console=plain --no-daemon '-Dkotlin.compiler.execution.strategy=in-process' --max-workers=1
```

Go 작업 트리에서는 아래와 같이 새 산출물을 선택한다. 기본 실행은 커밋된 fixture만 사용한다.

```powershell
$env:TRADING_REVIEW_KOTLIN_DELEGATION_VECTOR='C:/develop/refinvest/api/refinvest/app/build/delegation-interop/vectors.json'
go test -count=1 -run '^TestKotlinIssuerInterop$' ./experiments/memberauthority
```

이 환경변수는 테스트 전용이며 production config/환경 예시에 추가하지 않는다. sibling checkout은
test 입력의 명시 선택일 뿐 runtime dependency가 아니다. CI의 전체 Go/PG 검증과 로컬 선택 검증을 구분한다.

## 미구현·미실행

Core는 명시 생성 가능한 issuer capability까지이며 자동 Bean/proxy/HTTP·권위 state/endpoint·키 공급/회수·
실제 Member/caller/kid/jti 차단 commit·callback 부하를 구현/실행하지 않았다. Go verifier는 기존
격리 parser를 사용했고 production library 선정/독립 보안 리뷰·HTTP 입력/error/trace·현재 authority·
owner query 연결·운영 활성화는 별도다. 선택 vector로 모든 Unicode/키/registry 지원 범위를 입증하지 않는다.

이번 변경은 Go test/fixture/문서만이다. cmd/internal production 코드·Go module·DB migration·secret/env는
변경하지 않는다. 실제 HTTP/DB E2E·Core TR writer 인계·DB history/ID/복원 gate를 완료 처리하지 않는다.
선행 Core #147과 실제 Core issuer PR을 먼저 반영한다.
