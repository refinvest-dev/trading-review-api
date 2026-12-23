# ImportSession 신규 생성 모델

상태: **Domain의 신규 RECEIVED 생성 모델만 구현**. [ADR-084 정본](https://github.com/refinvest-dev/context/blob/988ba63b9f0eecb8d9cdf83845964ea8d5d30029/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)과
[착수 범위](../design/import-create-implementation.md)를 따른다. [검증 기록](../../engineering/IMPORT_SESSION_DOMAIN_VERIFICATION.md)에서 실제 검사/미실행을 구분한다.
이 문서는 Domain 범위다. 후속 [Application/Tx Store·조립](30-import-creation-admission.md)과 [검증 기록](../../engineering/IMPORT_CREATION_VERIFICATION.md)을 함께 읽는다. 실제 승인 registry/provider·HTTP/Worker·기존 전체 Session 복원/운영 인계는 별도다.

## 상태와 책임

[Session](../../internal/modules/tradingrecord/importing/internal/domain/session.go)은 Aggregate struct를 먼저 두고 자체 private field를 소유한다.
New는 명시 typed ID/now·두 timezone/mode·Policy/Versions와 ACTIVE Book의 [BookParent](../../internal/modules/tradingrecord/importing/internal/domain/parent.go) 값을 받는다. BookID/owner는 부모에서 계승하며 임의 입력으로 따로 받지 않는다.
ID 생성·clock·DB/SDK·JSON decoder·등록 version 조회는 없다. 실제 Snowflake 발급은 Application의 allocator 주입 책임이며 실제 node registry/운영 연결은 별도다.

| 경계 | 구현한 의미 |
|---|---|
| New | RECEIVED, version/generation 0·deletionPending false, 같은 created/updated instant |
| parent | BookParent의 양의 ID/owner·ACTIVE·MVP mode 일치. 저장된 Book 전체의 검증은 Import Store가 잠금 안에서 한다. 현재 DB Account/Book Guard나 authority 증명은 아님 |
| 입력 | 명시 source/review IANA 이름. Book timezone 상속/동일 강제·trim/alias 교체 없음 |
| 시각 | 명시 instant를 UTC/monotonic 없는 값으로 보존, nanosecond 임의 truncate 없음. zero/UTC 범위 초과 거절 |
| private validate | nil/zero·identity·입력/pin·신규 상태/시각 조합 재검사 |
| Snapshot | 검증 후 분리된 CreationSnapshot 반환. 오류면 부분 값 없음 |

부모/자식 metadata 시계를 서로 정렬하지 않는다. 소스 거래 시각·timezone rule·hash를 이 metadata 처리로 정규화하지 않는다.
key/clientRequestReference는 Application 요청 동등성 값이므로 Domain 필드나 원문 보관으로 선제 추가하지 않았다.
새 Session에 Artifact/Run/Revision 모델·행동을 생성하지 않았으며 Validate/Retry/삭제 전이도 없다.

## pin과 복사

[Policy](../../internal/modules/tradingrecord/importing/internal/domain/policy.go)와 [Versions](../../internal/modules/tradingrecord/internal/domain/versionset/versions.go)는 Domain 내부의 typed 값이다. HTTP/DB JSON 타입이나 등록 승인 token이 아니다.
Policy의 명시 ID와 BOOK_LIFECYCLE evidence 범위, Normalizer/Reconstruction 필수 구성·선택 Analytics 및 hash 형태를 검증한다.
version ID는 유효 UTF-8·최대 200 code point·비공백/비제어 형태이며 latest/current 같은 명시 mutable label을 거절하고 원 값을 보존한다.
Domain이 정책 V1을 default로 채우거나 source digest의 새로운 전용 형식을 도입하지 않는다.

- Normalizer는 두 role dialect·adapter/normalizer/canonical schema·digest/hash를 보존한다.
- Reconstruction은 명시 terms map·policy/reconciliation/review/evidence·digest/hash를 보존한다. 미정 instrument 단계의 명시 empty map은 허용하고 누락 nil은 거절한다.
- Analytics가 있으면 현재 API의 세 필수 metric version과 rule/config/evidence·digest/hash를 보존한다. 없으면 nil을 유지하며 새 analytics pin을 만들지 않는다.
- terms/metric map과 Analytics pointer는 New 입력 및 매 Snapshot에서 복사한다. 외부 mutation이 Session에 닿지 않는다.

이는 **구조 검증**이다. hash 문자열의 실제 canonical digest 일치·implementation content addressing·등록/지원 조합·실행 가능성은 승인 provider가 검증해야 한다. 후속 metadata codec의 구조 검사만으로 승인하지 않는다.
canonical bytes·JSON field명/정렬·정규화 input projection을 Domain struct 직렬화로 정의하지 않는다. 기존 versionSetJson/legacy bytes를 변환한 것도 아니다.
source oracle의 opaque digest 예시를 이유 없이 sha256 URI만 허용하도록 제한하지 않는다. 실제 배포 digest 증명은 생략할 수 없다.

## 생성 Snapshot과 Restore

CreationSnapshot은 후속 Insert를 위한 분리된 값이다. 기존 Session 전체의 저장 스키마·API DTO가 아니다.
지원 상태를 RECEIVED로 명시하며 version/generation·상태를 변경하는 public setter가 없다.
이후 Create Store가 CreationSnapshot을 소비한다. Artifact/Run/Revision 관계는 구현하지 않았으므로 범용 Restore를 선제 추가하지 않았다.
RECEIVED는 실제 저장에서 artifact 0~2개일 수 있어 그 상태 문자열만으로 빈 신규 Session이라 판단할 수도 없다.

기존 VALIDATING/ACCEPTED 등의 replay는 command Store의 bounded 원 mapping/creation receipt로 처리한다.
일반 Aggregate Restore는 실제 지원 상태·Artifact/current Run/Revision 등 필수 관계가 준비될 때 별도로 추가한다.
New의 default로 저장 이상/legacy pin 누락을 보정하거나 진전 상태를 RECEIVED로 되돌리지 않는다.

Domain New의 ErrInvalidInput과 parent 오류, Snapshot의 ErrInvalidState에는 HTTP status/driver 원문이 없다.
주입된 ID/pin 오류를 client 400으로 바꾸지 않도록 Application이 **값의 출처**를 고려해 mapping한다.

## 고정 timezone catalog 공유

[ianazone](../../internal/platform/ianazone/ianazone.go)은 Book·Session·Analysis config가 공유하는 작은 순수 기술 leaf다.
기존 598개 이름·asset hash·원문을 그대로 이동했으며 timezone rule/alias 정책을 새로 정의하지 않는다.
[Book.ValidReviewTimezone](../../internal/modules/tradingrecord/book/internal/domain/timezone.go)은 기존 호출자를 위해 같은 판정을 위임한다.
host Local/ZONEINFO·time.LoadLocation·외부 파일 I/O에 의존하지 않는다. 단위 테스트는 각 package 옆에 두고 별도 module.go·부모 class·Repository interface는 만들지 않는다.
