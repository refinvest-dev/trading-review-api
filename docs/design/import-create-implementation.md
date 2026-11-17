# CreateImportSession 격리 구현 착수 범위

검토일: 2026-11-17. Go 기준 `5a398b9a1293fb6c90190f4cbb15005924c956e6`, Context `05113497520c9425d9ec9f130d5902797adefac1`, Core `f7fe434a8d65d0d826d9750da0272cb04f8189a5`.
**상태: 다음 구현 단위를 좁힌 착수 검토안. 새 업무 구현 전환·제품 후보 채택·HTTP 활성화 승인이 아니다.**
[Import 전체 설계](importing-usecases/README.md)의 첫 Create만 대상으로 한다.
[현재 구현 현황](../../engineering/IMPLEMENTATION_STATUS.md)과 [이번 조사 기록](../../engineering/IMPORT_CREATION_SCOPE_REVIEW.md)을 함께 읽는다.

## 선택한 다음 단위

Account/Book 생성·단건/목록 이후, 현재 Book 아래 **빈 RECEIVED ImportSession과 원 command mapping을 같은 Tx로 만드는 능력**을 우선 권고한다.
작은 수직 단위로 Domain → Application/작은 Store → PostgreSQL/조립 → 격리 수용을 연결한다.
모든 Domain이나 모든 Repository를 먼저 구현하는 순서를 택하지 않는다.

| 포함할 후보 | 이번 단위에서 제외 |
|---|---|
| 새 Session의 typed ID·소유 Book/owner·선언 입력·정책/버전 pin·생성 불변식 | Artifact 업로드·Object/암호화·CSV/정규화 계산 |
| Create Command/SessionID Result·현재 authority 주입·Account/Book write Guard | Validate/Retry·Run/Dispatch·Worker·Publication·ACK |
| request namespace fence·현재 Guard·Insert/Complete 원자성·known replay | Session 상세 Get/List·quality response·full HTTP 응답 조립 |
| 명시 ID/시각·Tx 밖 pin 준비·Tx 안 최종 검증·동시성/rollback 계획 | 실제 Member/issuer·Core relay·route·migration/운영 DB 인계 |

새 Session은 artifact 0개, Run/Dispatch/Revision 없음, status=RECEIVED, version/generation=0, deletionPending=false다.
Book.latest pointer나 기존 Session·Run을 갱신하지 않는다. 파일 두 개가 모여도 명시 Validate 전에는 계산하지 않는다.
V3의 `trading_normalization_active_session_uq`는 **한 Session의 active NormalizationRun 제약**이다.
이름만 보고 Book당 RECEIVED Session 하나라는 unique나 접수 제한을 추가하지 않는다.

## 현재 source와 정본의 차이

| 근거 | 실제 관측 | 적용 판단 |
|---|---|---|
| [Core Create](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt) | Account→Book lock/ACTIVE 확인 뒤 claim, POLICY는 고정 V1, currentJson은 신규 분기에서만 저장 | 기존 사실. Go의 전체 writer/carrier 준비·pin/replay 후보를 이미 구현했다고 보지 않음 |
| [Core Session](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/TradingImportSession.kt) | create는 RECEIVED/빈 artifact; raw-only는 generation 증가와 deletionPending을 구분 | 생성과 실행/삭제 상태를 분리. generation>0만으로 전체 삭제라 판정하지 않음 |
| [API §5.1](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_API.md#51-import-requeststatus) | optional policy는 admission에서 immutable ID로 resolve하여 저장 | mutable latest 저장·기존 pin을 오늘 current로 교체 금지 |
| [현재 request schema](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/openapi/core-api.yaml) | 두 timezone·declaredPositionMode 필수, nullable policy/reference, reference maxLength=100 | API req/res와 C/Q/Result 분리. 별도 Create VersionSet 필드 추가 없음 |
| [IC-P02/03 후보](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_IMPORT_CONTRACT_DRAFT.md)·[replay 후보](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_IMPORT_REPLAY_DRAFT.md) | Create exact pin·Validate 확인·원 policy로 replay를 제안 | ADR-076 DRAFT 유지. 문서 merge/다른 Workflow 정책으로 자동 채택하지 않음 |
| [ADR-083](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md) | ARCHIVED parent/Book의 metadata Get/List만 허용 | metadata read Guard를 Import 생성/replay의 write Guard로 재사용하지 않음 |

이번 검토에서 새 VersionSet·profile·hash·error registry를 만들지 않는다. 정본/후보 대조를 새 제품 규칙으로 구현하려면 Context에서 해당 범위를 먼저 결정한다.

## Command·Result와 Domain

설명용 내부 Command 필드 후보다. HTTP body에 OwnerID를 허용하거나 아래 타입을 실제로 생성한 것이 아니다.

```go
type Command struct {
    OwnerID                string
    BookID                 string
    Key                    string
    SourceTimezone         string
    ReviewTimezone         string
    DeclaredPositionMode   string
    DataPolicyVersion      *string
    ClientRequestReference *string
}

type Result struct {
    SessionID string
}
```

검증된 경로만 OwnerID를 공급한다. 권위 callback은 필수이며 Tx 밖에서 매번 검증한다. 숫자 ID나 Member FK는 인증 증명이 아니다.
Domain에는 typed ID, 명시 시각·현재 부모의 검증된 값·승인된 pin을 전달한다. HTTP/SQL/JSON decoder·clock/registry I/O를 넣지 않는다.

- Session struct를 파일 상단에 두고 자체 private field를 선언한다. BaseAggregate·거대한 Snapshot embedding을 도입하지 않는다.
- New와 private validate는 신규 RECEIVED 불변식을 검사한다. ID·owner/Book·MVP mode·timezone·pin/정책·시각/동시성 값을 명시한다.
- Restore는 실제 저장 상태의 재조립이다. 신규 New의 기본값으로 손상/legacy 누락을 채우지 않는다.
- 기존 ACCEPTED/VALIDATING Session replay를 지원하려고 RECEIVED 전용 모델에 Run/Artifact/Revision을 없던 것으로 복원하지 않는다.
  첫 Create의 known replay는 필요한 owner/parent·생성 pin·현재 lifecycle와 mapping을 읽는 **bounded 전용 값**을 우선 검토한다.
  이를 전체 Aggregate 복원이나 Session 상세 Query 완료로 표시하지 않는다. 전체 Restore는 각 상태의 실제 필수 관계를 지원할 때 추가한다.
- Artifact·NormalizationRun의 빈 패키지/더미 interface·업무 전이는 선제 생성하지 않는다. optional/mutable 값은 경계에서 복사한다.

timezone은 Book의 reviewTimezone을 자동 상속하거나 같은 값으로 강제하지 않는다. 기존 고정 IANA catalog 사용 가능성을 검토하되,
새 Domain이 Book의 특정 helper에 무분별하게 결합되지 않도록 작은 의미 공유 여부와 Java/Go 허용 이름 차이를 확인한다.
host 파일에 의존하는 `time.LoadLocation` 성공만으로 저장 pin/정본 유효성을 판정하지 않는다.

권고 배치는 현재 모듈 안에서 얕게 시작한다. 아래는 구현 시 필요한 파일의 후보이며 빈 디렉터리를 생성한 것이 아니다.

```text
tradingrecord/
  contract/importcreate/command.go           # 실제 모듈 외부 caller용 C/Result·safe 오류
  import_wiring.go                           # 기존 Module과 Runner/ID/권위 연결
  internal/domain/importing/session.go       # Session·New·private validate, 필요한 복원 경계
  internal/application/importing/create.go   # 입력/Guard·원 pin/replay·신규 접수 흐름
  internal/port/outbound/persistence/import_creation.go
  internal/adapter/outbound/postgres/importing/create.go
  tests/integration/importcreate/            # 실제 Tx/멱등·부모 Guard 수용 시
```

단위 테스트는 대상 package 옆에 둔다. 기능이 커질 때 같은 package의 응집된 파일로 나누고 `create/service/impl`이나
계층마다 module.go를 추가하지 않는다. 외부 caller가 아직 필요 없다면 C/Result는 inbound port에 둘 수 있으며 같은 타입을 중복 선언하지 않는다.
module root는 조립만 하고 Domain/Application이 Module handle·기술 Scope를 받지 않는다.

## Store·Tx와 실행 순서 후보

[ADR-0001](../adr/0001-transaction-bound-capabilities.md)·[통합 IT-T01](importing-decisions.md#it-t01--공통-잠금-우선안-정합화)을 따른다.
현재 Account/Book creation Store의 형태는 참고이며 Import에 필요한 능력을 의미 없이 거대 Repository에 추가하지 않는다.

| 능력 후보 | 필요한 의미 |
|---|---|
| owner-filtered mapping 조회 | 최초 resource/policy binding과 New/Completed/Incomplete를 구분. NULL→0 금지 |
| AcquireFence | owner+`createTradingImportSession`+key 직렬화, business Tx 안의 잠정 상태. 아직 conflict/replay 확정 아님 |
| LoadParentByBookID | owner-filtered 부모 탐색 뒤 Account→Book의 현재 write Guard·관계 재검증 |
| CompareClaim | Guard 뒤 payload 비교. 같은 key/다른 Book은 같은 namespace 안의 conflict |
| LoadCreationReceiptByID | command replay용 값. 원 owner/Book·정책 pin과 현재 삭제 상태를 검증; 순수 상세 Query와 구분 |
| Insert·Complete | 새 RECEIVED row와 원 claim/resource 연결을 같은 실제 Tx로 저장 |

일반 Update/SaveAll/forUpdate bool은 필요하지 않다. Reader는 후속 순수 조회용이며 command replay용 로드는 Store 책임이다.
메서드 서명·typed receipt/error와 private row는 실제 소비자 구현 시 구체화한다. public contract에 pgx/Scope/Domain을 노출하지 않는다.

```text
입력/현재 authority 검증
  → committed mapping 사전 확인(필요할 때; miss는 신규 확정이 아님)
  → 신규 후보의 ID·승인된 immutable pin 준비(Tx 밖)
  → 하나의 business Tx
      request namespace fence
      → 검증된 공통 carrier(도입한다면) → Account → Book → 기존 Session
      → 현재 owner/관계/삭제·operation Guard
      → 원 payload/binding 비교
      → known replay 또는 RECEIVED Insert + mapping Complete
  → commit 뒤 SessionID 반환
```

외부 registry/Compute/Storage 호출은 Tx 밖이다. 신규 후보를 준비한 뒤 경쟁에서 지면 승자 mapping/pin으로 replay하며 후보로 덮어쓰지 않는다.
ID 소모는 허용하지만 미사용 ID를 재사용하지 않는다. resolver의 현재 값과 원 receipt의 pin은 다른 값이다.
carrier의 실제 관계/legacy 설치·모든 writer 참여는 아직 기술/운영 조건이다. 기존 Account에 누락 carrier를 lazy upsert하거나
scope-first 경로와 무검토 혼용해 전체 삭제 정합성을 보장했다고 하지 않는다. 격리 fixture 성질과 전체 writer 증명을 구분한다.
Scope 누락/종료·foreign pool·중첩을 오류로 거절하며 callback 안 비동기 DB 작업은 없다.

## 먼저 확정할 좁은 결정

| ID | 쟁점과 권고 | 확정 위치/다음 영향 |
|---|---|---|
| CIS-G01 | 생성 exact pin과 원 policy replay를 함께 좁혀 검토. 생략 policy를 replay 때 새 current로 resolve하지 않는 IC-P02/03 방향을 권고 | Context 제품 의미. Validate/Retry 전체·registry 운영까지 자동 채택하지 않음. active 설명/legacy mapping·지원 profile과 전환 조건 명시 |
| CIS-G02 | legacy A fingerprint 유지. parts는 BookID decimal→sourceTimezone→reviewTimezone→mode→resolved policy→reference 또는 빈 문자열 | 기존 source byte codec 보존. absent/null/empty reference·명시 policy와 동일 resolved policy의 동등성 및 원 pin 복구를 CIS-G01과 함께 확정 |
| CIS-G03 | reference 길이: Kotlin String.length는 UTF-16 unit, OpenAPI maxLength와 Go len/rune 수는 다른 기준. Unicode scalar 수 기준을 우선 권고하되 현재 호환성 변화는 명시 | Context public/consumer 계약 결정 후 적용. Workflow ADR-082 budget을 Import에 그대로 적용하지 않음. trim/NFC·대소문자 정규화 없음 |
| CIS-G04 | 신규 생성은 현재 ACTIVE parent·MVP 조합을 요구하는 기존 경계를 유지. known replay의 archive/terminal/raw-only·삭제 구분은 별도 표로 확정 | ADR-083 확대 금지. 현재 접근 가능한 원 Session receipt를 돌려주되 새 실행/업로드 권한을 만들지 않는 방향을 권고. generation>0 일괄 차단 금지 |
| CIS-G05 | exact VersionSet의 승인/해석·실행 가능성 검증, currentJson 비공백만으로 충분하지 않음 | 실제 provider/profile·핀 원문/typed 검증·지원 집합과 legacy 누락 처리. Domain에서 임의 current/default 채우기 금지 |
| CIS-G06 | request fence/carrier·부모/Session 잠금·멱등 Complete의 실제 binding과 오류 우선순위 | Go 상세 Store/fixture/전체 writer 검증. 최종 schema/history·단일 writer/ID 인계는 별도 운영 범위 |

G01/02/04는 하나의 Create 제품 선택 범위로 묶어 논의하는 것이 좋다. G03은 public Unicode 경계, G05/06은
provider·저장 기술/legacy 증적을 포함한다. 같은 이름의 DRAFT를 한꺼번에 승인하거나 구현 중 조용히 정책을 바꾸지 않는다.
계산 계약/미래 Validate 전체를 먼저 구현해야 Create의 순수 모델 검토를 할 수 있는 것은 아니다.

fingerprint A는 각 part의 UTF-8 byte 길이 ASCII decimal + NUL + 원 UTF-8 bytes를 누적한 SHA-256 hex다.
[Core helper](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt)를 기준으로 대조한다.
key/owner/trace/clock/새 ID는 payload parts에 추가하지 않는다. owner·operation은 namespace다.
전체 VersionSet JSON을 기존 Create fingerprint에 새로 넣거나 normalization logical SHA를 재사용하지 않는다.

## 미실행 수용 계획

아래 CIS-A는 이 문서의 로컬 계획 ID다. 정본 TR-ACC를 새로 정의하거나 실행 성공으로 표시하지 않는다.

| ID | 확인할 경계 |
|---|---|
| CIS-A01 | New의 RECEIVED/빈 slot·Run/Revision 부재·version/generation·UTC metadata, 잘못된 mode/zone/pin/ID·시각 거절 |
| CIS-A02 | canonical positive decimal int64·2^53 초과 보존·key ASCII/길이, reference 100/101 및 supplementary 문자 경계 |
| CIS-A03 | authority 매번 호출·Tx 밖·실패/취소 시 DB/ID/신규 pin 접수 없음. 실제 Member 권위는 별도 |
| CIS-A04 | foreign/absent·Account/Book tombstone·ACTIVE/ARCHIVED·잘못된 부모 관계와 MVP 조합. metadata read 허용과 혼동하지 않음 |
| CIS-A05 | 동일 key/payload 동시 생성은 Session 1개·mapping 1개. 다른 Book/입력은 conflict·추가 Session 없음 |
| CIS-A06 | 생략/null/명시 policy·reference absent/null/empty·원문 Unicode/NFC/NFD의 byte oracle·원 pin으로 replay |
| CIS-A07 | resolver current 변경/장애·후발 승자 pin, legacy pin/mapping 누락·NULL resource·다른 owner/Book binding 손상 |
| CIS-A08 | RECEIVED→VALIDATING/terminal로 진전한 Session의 원 receipt replay. 현재 삭제/권한·raw-only와 full 삭제 구분 |
| CIS-A09 | Insert 후 Complete/부모 FK/commit 실패 전체 rollback, 부분 Result 미반환·부모 최신 pointer 비변경 |
| CIS-A10 | 삭제 차단/parent 상태 변경과 Create 경합, same key/different parent와 carrier/암묵 FK/unique 잠금 |
| CIS-A11 | missing/closed/foreign/nested Tx·callback 취소/panic cleanup, ID/pin provider I/O가 business Tx 밖임을 확인 |
| CIS-A12 | 응답 유실·commit UNKNOWN은 원 key/권위 fence로 복구. SELECT 0건만으로 재접수/미접수 확정 금지 |

[TR-ACC-IMPORT-001/004/007](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_ACCEPTANCE.md)과
[정본 상태 전이](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_ACCEPTANCE.md#31-tradingimportsession)의
생성/명시 Validate·timezone 부분만 연결한다. Create 격리 테스트로 dual-artifact/Compute/publication 전체 시나리오를 닫지 않는다.
이번에는 SQL/DDL·DB/부하·HTTP/E2E·새 Go 테스트를 실행하지 않았다.

## 후속 진행 순서

1. CIS-G01/02/04의 Create 한정 채택 범위와 G03 길이 의미를 Context에서 논의한다. 미채택 부분은 그대로 남긴다.
2. 승인된 pin profile/provider와 실제 Store 원자 경계·legacy 범위를 고정하고 명시적 격리 구현 전환을 정한다.
3. New/생성 불변식 → 작은 Application/Store·조립 → 실제 PostgreSQL 수용/기존 회귀 순으로 구현한다.
4. Get/List·Upload·Validate/Retry/Worker는 각각 후속 단위다. HTTP/권위/운영 인계는 별도 조건으로 유지한다.
