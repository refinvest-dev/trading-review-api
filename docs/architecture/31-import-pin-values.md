# Import pin 값과 Native binding

상태: [소비자 계약](../design/import-pin-consumer-contract.md)의 **1번 값/순수 검증을 격리 구현**했다.
[검증 기록](../../engineering/IMPORT_PIN_VALUES_VERIFICATION.md)의 실행 범위와 IPC-A별 공백을 따른다.
이 문서는 1번 순수 값 구현을 설명한다. 후속 [32번 Native 연결](32-import-native-admission.md)에서 기존 Create/Store/receipt·조립에 연결했다. 실제 provider·HTTP/Worker는 별도다.

## 실제 배치와 책임

| 위치 | 역할 |
|---|---|
| [port/importpins/values.go](../../internal/modules/tradingrecord/importing/internal/port/importpins/values.go) | PinnedValues의 구조 검사·원 JSON 보유·terms/Analytics map 복사 |
| [port/importpins/origin.go](../../internal/modules/tradingrecord/importing/internal/port/importpins/origin.go) | copyable NativeOrigin·명시 hash rule·ASCII ID/원 SHA 참조 검사 |
| [port/importpins/prepared.go](../../internal/modules/tradingrecord/importing/internal/port/importpins/prepared.go) | immutable Artifact/ArchiveInputs·PreparedSelection·역할별 bytes 예산과 digest 연결 |
| [adapter/importpins/native.go](../../internal/modules/tradingrecord/importing/internal/adapter/importpins/native.go) | 선택한 Native pin의 hash/typed-raw·manifest/profile/evidence/terms binding. I/O 없음 |
| [binding_json.go](../../internal/modules/tradingrecord/importing/internal/adapter/importpins/binding_json.go) | 제한된 원문에서 selected binding projection·중복/대소문자 alias/unknown·UTF-8/escape/depth 검사 |
| [pinidentity](../../internal/modules/tradingrecord/importing/internal/adapter/importpins/pinidentity/README.md) | 해당 Adapter가 실제 소비하는 ADR-085 N/R-only parser·scoped canonical JSON·세 hash |

타입마다 directory를 만들지 않았다. identity의 객체 parser/canonicalizer는 기존 codec과 별도 책임/선언을 갖는 leaf package 하나로 분리했다.
중첩 internal을 더 추가하지 않으며, module의 기존 internal이 접근 범위를 통제한다. Go module/의존성·1번 당시 module.go/조립 옵션은 바꾸지 않았다. 후속 조립 변경은 32번을 따른다.

## 생성과 검증의 층

| 경계 | 실제 보장 | 별도 책임 |
|---|---|---|
| NewPinnedValues(Selection) | 유효 Domain 구조·UTF-8/원 pin byte 상한·map/Analytics 깊은 복사 | raw/typed 동등성·Native hash·legacy profile 증명은 하지 않음 |
| NativeOrigin.Validate | V1 hash rule 식별·1~100 ASCII artifact/profile ID·64자리 lowercase SHA 참조 | owner 권위·실제 지원/신뢰 승인 아님 |
| NewArchiveInputs | role별 nonempty bytes/예산·보유 사본의 SHA·원문 그대로 보존 | JSON Schema/role 의미·외부 신뢰 아님 |
| NewPreparedSelection | nonzero 값·초기 Analytics 없음/terms nonempty·Origin과 각 원 artifact digest 연결 | 해석한 metadata의 profile 의미·release 승인을 생성자로 증명하지 않음 |
| BindNative | 신규 rule의 세 hash·원 JSON/typed pin·선택 policy/profile/evidence·원 terms ID/전체 version map·초기 scope의 일치 | 전체 V1 Schema·미선택 profile/전체 release·외부 expected SHA/build/report/Compute actual descriptor 승인은 아님 |

factory는 현 시점 합성 입력을 소비하는 순수 seam이다. 실제 trusted provider는 전체 공급 Schema/신뢰/지원 검증을 만족한 자료를 이 경계에 연결해야 한다.
NewPinnedValues에 임의로 주어진 raw/typed 값이 구조상 통과하더라도 BindNative에서 다르면 거절한다.
공통 값에 Analytics/명시 empty terms를 보존할 수 있지만 신규 PreparedSelection은 이를 지원 profile로 받아들이지 않는다.
출처가 없거나 hash rule이 불명확한 값에서 legacy decoder를 추측하지 않는다. 실제 legacy proof/reader는 추가하지 않았다.

```text
기존 profile별 Decode → NewPinnedValues (owned metadata)
원 bytes → NewArchiveInputs (owned raw SHA)
명시 NativeOrigin + 값/원 bytes → BindNative
  → Native identity → typed/raw 비교 → selected metadata binding
  → PreparedSelection (내부 불변 값, 승인/접수 완료 표식 아님)
```

호출 순서를 startup/request 경로에 설치한 것은 아니다. 새 생성자의 반환 값만으로 profile/배포를 승인하지 않는다.
Terms의 가격 등 descriptor가 같은 version ID 아래 일관되게 바뀌어도 binding 검사만으로 외부 지원을 승인할 수 없다.
이를 실제로 통과하는 negative control로 검증했고, 실제 source/Compute/release 승인 gate를 남겼다.

## 보유와 가독성

PinnedValues는 private Policy/Versions/raw를 보유하며 Versions()는 terms map·Analytics pointer/map을 복사한다.
Policy/raw string은 값으로 반환한다. NativeOrigin은 string 필드만 갖는 copyable 참조 값이며 PreparedSelection이 자기 사본을 보유한다.
Artifact는 입력 bytes를 immutable string으로 고정한 뒤 그 사본의 SHA를 계산한다. Raw/Size/SHA는 원 저장 입력을 설명하며 canonical pin hash와 다르다.
ArchiveInputs/Origin 반환 값을 바꾸거나 여러 독자가 getter 결과를 수정해도 보유 값은 변하지 않는다.
trusted loader가 같은 준비 값을 재사용할 수 있으며 getter마다 전체 artifact/catalog를 복제하지 않는다. 실제 동시 snapshot heap/처리량 상한은 측정하지 않았다.

## 오류와 호환 경계

Port의 ErrInvalidValues/ErrUnsupportedProfile/ErrBinding/ErrIdentity/ErrBudget은 새 내부 값/검증 오류다.
1번 당시 public contract/importcreate·HTTP registry/오류 변환에 연결하지 않았다. 후속 32번에서 기존 안전한 오류로 번역했으며 새 공개 code는 없다.
원 hash rule 미지원·N/R-only 부적합, 값/참조 불일치, identity 실패와 byte/count/depth 예산 초과를 구분한다.
기존 Decode/Selection의 구조/원문 동작과 모든 기존 stored row/JSON/hash는 유지한다. Native verifier를 과거 receipt에 일괄 적용하지 않는다.

## 후속 연결

후속 [32번](32-import-native-admission.md)에서 아래 2번의 명시 격리 구현을 완료했다. [검증/잔여 조건](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)을 따른다. 1번 당시 다음 단위는 [소비자 계약의 2번](../design/import-pin-consumer-contract.md#구현과-수용-순서)을 명시 범위로 잡는 작업이다.
기존 Create 입출력/조립을 Native 준비 값으로 연결하고 command Store의 Origin/archive·Insert/Complete·원 receipt,
준비 실패 replay-only/miss rollback/오류 번역을 실제 PostgreSQL에서 검증한다.
이번 값 구현/기존 CI를 그 수용 성공으로 표시하지 않는다. 실제 승인 provider·DB migration/legacy·HTTP/권위·운영 인계는 후속 gate다.
