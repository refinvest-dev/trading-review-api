# Owner Query 계약과 DB 인계 준비

> **2026-11-23 정책 갱신:** Context ADR-086이 두 metadata 단건 GET의 보안·authority 정책을 채택했다.
> [현재 적용 지도](../design/owner-query-auth-policy.md)가 우선하며 아래 DRAFT/미채택 표기는 원 source·격리 실험 당시 기록이다.
> JWT 수명/크기와 authority binding은 확정됐고 요청 budget 수치·실험 자원 상한·실제 issuer/state·HTTP/운영 수용은 별도다.

상태: 계약 검토·read-only 조사. [17번 조회](17-account-book-owner-queries.md)의 runtime은 바꾸지 않는다.
인증/HTTP·archive 허용·migration 적용을 이 문서만으로 활성화하지 않는다.

## Context 계약 초안의 위치

context ADR-074와 `docs/TRADING_REVIEW_OWNER_QUERY_CONTRACT_DRAFT.md`,
`openapi/drafts/trading-review-owner-query.yaml`은 **미채택 초안**이다. 현재 Core/Compute OpenAPI와
Go in-process contract의 정본 지위를 바꾸지 않는다. [서비스 경계](https://github.com/refinvest-dev/context/blob/main/docs/trading-review/TRADING_REVIEW_SERVICE_BOUNDARY.md)를 유지한다.
검토 초안의 내용을 Go 문서에 별도의 제품 정본으로 복제하지 않는다.

추천 초안은 TLS의 caller별 service Bearer credential과 별도 RS256 사용자 위임을 함께 요구한다.
caller/issuer/key/audience/subject/actor/scope/시간 검증과 **권위 Member 상태 확인**이 resource lookup
앞에 와야 한다. Go가 Core Member table을 인증용으로 읽거나 Compute key를 재사용하지 않는다.
Member authority wire·키 운영·철회 의미는 아직 없으므로 signature/TTL만으로 route를 연결하지 않는다.
60초 TTL·5초 skew/request budget 등 초안 수치는 production config에 넣지 않는다.

## Go 구현 순서

채택 후 필요한 실제 소비자를 기준으로 다음을 연결한다.

1. platform/security가 service credential·신뢰된 issuer/key와 JWT를 검증한다. raw subject/header를
   application actor로 바꾸는 우회 경로를 만들지 않는다.
2. inbound가 권위 Member access adapter를 호출하고 typed principal만 얻는다. authority 실패는 거절한다.
3. inbound의 작은 소비자 Query interface/함수에 bootstrap의 기존 owner query bridge를 주입한다.
   handler가 module root·Store·pgx를 받지 않으며 application 구현 package를 import하지 않는다.
4. 공개 contract의 값 DTO를 **명시 HTTP response**로 변환한다. Book의 AccountID는 wire의
   tradingAccountId로 매핑하고 내부 displayName/owner/generation·추정 latest pointer를 넣지 않는다.
5. 현재 request Context와 유한 active budget을 조회까지 전파한다. Runner cleanup은 독립 예산이다.
6. 오류·trace·Cache-Control·중계 mapping을 계약대로 구현하고 실제 Core→Go→DB 경로를 검증한다.

이 목록의 package/adapter는 아직 만들지 않는다. 기존 module.New/Bind와 bootstrap.NewOwnerQueries는
HTTP에 mount하지 않는다. 표준 ServeMux의 GET pattern이 HEAD도 처리하는 점을 고려해, 초안의 GET만
승격한다면 HEAD를 암묵적으로 노출하지 않도록 실제 adapter에서 검사한다.

## Archive의 현재와 제안

작성 당시 Book/parent ARCHIVED 보류 관측은 과거 source 기록이다. 후속 ADR-083과
[Book metadata 검증](../../engineering/BOOK_METADATA_VERIFICATION.md)에 따라 GetBook/ListBooks의 metadata
조회만 격리 구현/검증했다. 생성/replay·삭제/grant 권한을 완화하지 않는다. 실제 authority·HTTP/Core
consumer·DB 인계와 운영 수용은 별도이며 ADR-086의 인증 정책 채택으로 완료 처리하지 않는다.

## DB 조사 결과와 적용 판단

[조사 기록](../../engineering/OWNER_QUERY_HANDOVER_REVIEW.md)과
[source/장부 대조](../../engineering/owner-query-handover-evidence.json)에 실제 관측을 기록한다.
integration은 public.integration_core_trading_migrations 장부를 사용한다. 이 filename-only 장부는
Flyway history/checksum을 대신하지 않는다. V11 이후 미기록을 미적용으로 해석해 재실행하지 않는다.

현재 판단은 **baseline/migration 적용 보류**다. source migration 번호·이력·전체 FK/catalog·데이터
조건을 실제 인계 DB에서 검증한 뒤 별도 승인 가능한 계획을 만든다. Go가 Core migration을 가져와
21을 자동 baseline으로 쓰거나 Member/Strategy/Backtest/Auth DDL을 실행하지 않는다.

## 권장 migration authority 분리안

검토안은 기존 Core의 global V1~V21 파일·history/checksum을 보존하고, 향후 Go의 Trading Review 전용
history/번호 공간과 service 전체 순서를 별도로 두는 것이다. Record/Analysis의 파일 소유권은
분리하되 동일 Go migration 실행 순서를 사용한다. 아직 도구/table 이름·baseline marker를 생성하지 않는다.
이 안은 실제 history와 검증한 기존 schema가 있을 때만 적용할 수 있다.

Core startup Flyway와 Go migrator가 같은 table을 함께 변경하지 않도록 DDL authority를 지정한다.
Core 기존 Trading Review 업무/Worker는 전환 시 비활성화하고 ORM 자동 schema update를 허용하지 않는다.
현재 Core source는 ddl-auto=validate이며 baseline-on-migrate=true/version=0이다. 이 설정을 Go나
실제 인계 절차에 복사하지 않는다. history가 불명확한 DB에서 Core startup을 migration 확인의 대용으로
실행하지 않는다. startup이 baseline/DDL을 시도할 수 있기 때문이다. Core의 과거 migration에 Core 소유 DDL이 섞여 있으므로 source
feature 디렉터리만 보고 Go 실행 권한을 판단하지 않는다.

## 남은 gate

ADR-074/Member authority·TLS/key rotation·archive/public mapping의 검토와 계약 승격,
실제 인계 DB의 history/catalog/데이터 검증·DDL authority·복구 리허설을 먼저 완료한다.
그 뒤 HTTP adapter/서명·위임·권한/취소 통합 검증과 Account/Book 생성·멱등 접수로 진행한다.
기존 G01~G06·ACK 초안의 잔여 조건과 서비스 E2E 범위는 유지한다.

## Authority 보완안과 실험

[19번 설계](19-member-authority.md)에서 context authority/키 운영 보완안과 Go 격리 TLS 실험을
연결한다. endpoint/response binding은 초안으로 구체화했지만 Core 상태·issuer·DB/운영 구현은 없다.
앞 절의 미확정 gate는 이 보완안의 검토·구현·실제 검증으로 이어지며 runtime 활성화 근거가 아니다.
