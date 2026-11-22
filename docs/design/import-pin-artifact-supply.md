# Import 승인 artifact·원 terms 공급 경계

상태: ADR-085의 원 출처/terms 의미를 적용하는 **Go 공급 기술 설계**다. [provider 격리 구현](../architecture/33-import-pin-provider.md)은 전체 검증/불변 선택·명시적 조립까지다. 실제 승인 artifact·보호된 신뢰 설정·운영 설치는 아직 없다. [ADR-0005](../adr/0005-protected-import-pin-installation.md)·[설치/승인 정책](import-pin-installation-policy.md)으로 local 파일과 exact 승인 record·실패/교체 규칙을 확정했다.
[manifest envelope V1](import-pin-manifest.md), [출처 물리 저장 우선안](import-pin-physical-storage.md), [Compute 대응](import-pin-compute-mapping.md)을 함께 읽는다.

## 세 artifact와 승인 경로

| 공급물 | 고정할 대상 | 신뢰 근거와의 차이 |
|---|---|---|
| manifest | 원 bytes·manifest ID·profile/policyBindings·exact VersionSet 원문 | 파일 SHA와 ID만으로 지원 승인하지 않음 |
| approval evidence | 승인한 policy/profile·pin 규칙/값·terms 참조·producer/reader 구현 digest와 검증 근거 | manifest에 적힌 evidence SHA의 자기 선언만으로 신뢰하지 않음 |
| terms snapshot | immutable 식별자·전체 instrument catalog·version과 actual descriptor의 정확 연결 | version label/map만으로 actual 값을 대체하지 않음 |

metadata archive에 들어간 사실도 승인 증거가 아니다. 신뢰된 배포 경로가 승인한 evidence/content와 실제 구현물을 검증한 뒤 provider를 조립한다.
사용자 request·임의 파일 경로·exported struct의 `approved=true`를 신뢰 입력으로 사용하지 않는다.
신뢰 anchor/허용 artifact 목록·release 배포/회수 주체의 실제 공급 방법은 구현 전 고정하고 검증한다. 이번에 새로운 서명 scheme·인증 endpoint를 만들지 않는다.

manifest/profile은 evidence SHA를 포함하므로 evidence가 다시 그 **완성 manifest byte SHA**를 필수 hash 입력으로 포함하는 순환 commitment를 만들지 않는다.
[payload V1](import-pin-supply-contract.md)에서 evidence의 policy·exact pin/profile·terms·실행물/report 결속과, 완성 manifest/evidence/terms를 연결하는 release Schema를 고정했다.
[신뢰/검증 계약](import-pin-release-verification.md)은 파일 밖 expected release SHA·측정 build·독립 report를 요구한다. 실제 신뢰 공급/승인 보고서는 미설치다. 자기 hash는 넣지 않고 원 bytes 전체를 checksum 대상으로 한다. 이 archive checksum을 기존 VersionSet/input/result hash projection에 넣지 않는다.

## actual terms snapshot

원 terms 공급은 Session의 선택 profile로 고정하고 실행 시 현재 catalog를 다시 선택하지 않는다.
Compute의 현재 [InstrumentDescriptor](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/model.py)와
[실행 입력 변환](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/normalization_execution.py)을 기준으로 실제 값과 wire 변환을 검증해야 한다.

| 데이터 | 검증할 내용 |
|---|---|
| catalog | 승인한 전체 instrument 집합과 terms map의 key 집합 exact 일치. nonempty·중복 ID 거절 |
| identity | instrument ID·venue/symbol·product family·settlement asset·terms version의 원 값 |
| 계산 값 | quantity step·price tick·contract multiplier·settlement precision의 정확 값/표현 |
| 무결성 | 원 snapshot bytes SHA와 신뢰된 식별자·profile/evidence 참조의 결속 |

위 표는 현 source의 비교 대상이며 새 공개 DTO/schema를 정의하지 않는다. decimal을 float64로 바꾸거나 version 이름이 같은 current 값으로 대체하지 않는다.
내부 map/slice 순서와 정본 Compute hash/semantic order를 구분한다. adapter의 projection이 기존 wire·input identity를 바꾸지 않는지 별도로 확인한다.
snapshot 파일의 byte checksum과 Compute instrument terms hash는 서로 다른 계약이다. envelope byte SHA를 실행 terms hash로 재사용하지 않는다.
[payload 계약의 terms/wire](import-pin-supply-contract.md#terms-snapshot과-기존-wire)에 8개 필드·decimal 원문·기본 scope와 공급 상한을 고정했다. 실제 Compute consumer 왕복/지원 수용은 후속이다.

신규 승인 전체 catalog가 pin의 대상이다. 업로드 후 사용 instrument subset으로 pin을 다시 만들지 않는다.
현재 Compute가 그 전체 입력을 exact 지원하는지 검증해야 하며 고정 vector의 synthetic terms를 실제 catalog 승인으로 간주하지 않는다.

## 조립·보관·receipt·실행의 분리

```text
배포/조립: trusted release → manifest/evidence/terms 제한 읽기
            → 구조 → identity → 지원/신뢰 → immutable provider snapshot
신규 Create: snapshot에서 policy/profile exact 선택 → prepared pin/출처/원 bytes
             → business Tx의 archive/Session/Origin/mapping 원자 저장
원 replay: 현재 authority/Guard → DB의 원 pin/출처/읽기 metadata → 원 receipt
후속 실행: 원 snapshot actual terms 로드 → Tx 밖 준비
           → 현재 실행 admission/Guard와 exact Compute 지원 확인
```

신규 준비가 끝난 뒤 provider가 교체돼도 prepared 값은 바꾸지 않는다. 최종 fence에서 기존 승자를 발견하면 승자의 원 pin/출처를 사용한다.
known replay는 현재 manifest 파일·승인 provider 가용성·과거 binary의 실행 지원을 요구하지 않는다.
원 artifact를 저장해 둔 경우에도 receipt가 archive 전체 파일을 매번 재검증/반환해야 하는지와 최소 읽기 projection을 구분한다.
필수 읽기 metadata/원 binding 손상은 Integrity다. 실제 terms/binary의 현재 실행 부재를 그 자체로 정상 receipt 부정 사유로 삼지 않는다.

공유 archive 우선안은 승인 파일/terms의 역사 metadata를 DB에 보관한다. 어떤 검증 결과를 최소 receipt로 물질화할지는 실제 소비자/예산 설계에서 고정한다.
이전 버전 지원이 끝났다는 이유로 아직 필요한 읽기 metadata를 지우지 않는다. 반대로 과거 executable을 무기한 보관한다는 정책을 추가하지 않는다.
DB 밖 Object 저장을 향후 선택하면 staged object의 adoption/purge fence·late create·실제 부재와 backup 복원을 별도 설계해야 한다.

## 내부 오류와 자원 계약

| 경계 | 내부 처리 |
|---|---|
| schema/중복/UTF-8/byte 한도·digest·신뢰/지원 불일치 | 유효 provider 생성 없음. 저장/실행 시작 없음 |
| 정상 provider의 신규 policy 미지원 | 기존 VERSION_UNAVAILABLE operation 의미 유지 |
| 원 읽기 profile 미지원 | 손상과 내부 진단을 구분하고 안전하게 중단. 임의 decoder 재시도 없음 |
| 검증된 원 출처/metadata 손상 | 기존 안전한 Integrity 경계. raw 파일·owner·driver/provider 원문 외부 노출 금지 |
| 취소/deadline·commit UNKNOWN | 기존 안전한 분류/정리·원 key 복구 보존 |
| 후속 실행 actual terms/구현 미지원 | 해당 execution admission의 기존 의미. current fallback·원 Session repin 없음 |

공개 오류 code/status는 추가하지 않는다. 설명용 내부 구분을 새로운 public enum으로 만들지 않는다.
파일 읽기/DB/Compute I/O는 context 예산·Close 책임을 명시한다. artifact bytes는 제한+1 읽기로 초과를 먼저 감지하고 전체 parse 전에 중단한다.

manifest는 기존 256 KiB·profile/VersionSet/depth/map 예산을 유지한다. [공급 예산 V1](import-pin-supply-contract.md#자원-예산과-읽기-책임)은 evidence 64 KiB·terms 256 KiB·release 32 KiB, 고유 artifact 최대 34개/합계 2 MiB와 depth/문자열 상한을 고정했다.
terms 128-entry 조건을 실제 snapshot byte 예산의 대체물로 사용하지 않는다. 여러 profile의 중복 artifact 공유·동시 request snapshot 보유 메모리도 측정한다.
request body의 ADR-082 한도를 이 공급 파일에 임의 복제하지 않는다. 현재 문서는 해당 loader의 메모리 상한/운영 처리량 측정 증거가 아니다.

## 다음 구현 전 종료 조건

1. [V1 payload/byte checksum/순환 없는 결속](import-pin-supply-contract.md)과 [외부 신뢰 입력](import-pin-release-verification.md)을 고정했다. 실제 배포 후보/승인자·보호된 공급 경로·측정 실행물/지원 보고서를 확보·검증한다.
2. evidence/terms/release Schema·예산·decimal/wire projection·[합성 정상/거절 사례](../../scripts/testdata/import-pin-supply/README.md)는 고정/정적 검증했다. 실제 profile/Compute 수용과 runtime loader 자원 측정을 수행한다.
3. 실제 legacy DB의 producer/원 mapping/형식 inventory·명시 decoder와 proof 설치 범위를 확인한다.
4. 물리 관계 후보의 FK/불변성·rollback/UNKNOWN·잠금/삭제/복원 수용을 [IPS-A01~10](import-pin-physical-storage.md#실행해야-할-수용-항목)으로 검증한다.
5. Native Store와 전체 검증 provider는 [명시 범위로 격리 구현](../../engineering/IMPORT_PIN_PROVIDER_VERIFICATION.md)했다. 실제 공급 승인/installer·runtime/HTTP·운영 인계는 관련 gate로 유지한다.

정책 재승인 단계가 아니다. 구체 공급 payload/신뢰 설정·DB 이력 증거가 없는 부분을 합성 파일이나 문서 merge로 충족했다고 표시하지 않는다.
