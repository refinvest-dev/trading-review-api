# Import pin manifest 계약·Compute 대응 검토

검토일: 2026-11-20. Go `33ea203d2215a4c37572361a106597456d6c0728`, Context `ff7d0695c737c005d2f605699105bbbc8501273b`,
Core `a25422c12a781d854713defc2f9cf4169aed70e2`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`를 기준으로 한다.
Context #83·Go #96 병합을 API로 확인했다. [파일 계약](../docs/design/import-pin-manifest.md)과
[Compute/hash 대응](../docs/design/import-pin-compute-mapping.md)을 작성했다.
제품 정본/기존 vector·실제 runtime·환경/DB를 변경한 작업이 아니다.

## 작성한 계약과 source 확인

- 공급 envelope V1의 profile/default/policy binding·원 VersionSet JSON string·승인 evidence digest 참조를 구체화했다.
- 전체 256 KiB·profile 16개·decoded pin 32 KiB·outer/inner depth 4/3·terms 128개 등 초기 기술 제한을 명시했다. 공개 API/legacy 읽기 예산은 유지한다.
- JSON Schema와 구조 전용 합성 예시를 추가했다. approvalEvidenceSha256의 0 반복 값은 실재 승인 artifact가 아니며 실제 provider에서 승인 근거 미확인으로 중단해야 한다.
- 실제 Compute nested→flat bridge가 이미 존재함을 확인했다. exact 필드/terms 비교와 nested component/composite hash 검증의 범위를 구분했다.
- Context identity fixture는 input identity byte/hash oracle이며 내부 component hash는 synthetic이라고 명시돼 있다. 원 fixture를 승인용 hash vector로 승격/재작성하지 않았다.
- repository source/fixture의 legacy inventory만 수행했다. 실제 DB 행·producer 이력/unknown field/원 mapping inventory는 아직 없다.

## 실제 정적 검사

| 검사 | 결과/범위 |
|---|---|
| envelope JSON Schema | Draft 2020-12 schema 자체 검사·합성 예시 shape 통과 |
| envelope/선택/예산/Unicode 변형 | 35개 local 사례의 예상 허용/거절 일치. provider/loader 실행은 아님 |
| Compute bridge 격리 비교 | 기존 source의 순수 함수 본문만 synthetic 값으로 실행한 9개 probe 일치. 실제 Compute package/service/HTTP 실행은 아님 |
| 기존 Context identity 검사 | `python -B scripts/verify-trading-normalization-identity.py` 통과. 기존 fixture/정적 OpenAPI 의미 범위, 기존 RefResolver deprecation warning 있음 |
| 문서/변경/보존 | 상대 링크/anchor·고정 source path·공백·허용 변경 범위와 환경/사용자 파일 20개 hash 검사 |

예산/선택 사례는 파일 262144/262145 bytes, pin 32768/32769 bytes, profile 16/17개, terms 128/129개,
instrument key 200/201 scalar, unknown/schema/중복 key·profile/ref/policy·승인 참조 형식·UTF-8/BOM/surrogate/trailing token·정상 U+FFFD를 포함한다.
Schema만으로 바이트/중복 key/원문 Unicode/교차 참조/approval 의미를 검증하지 못하므로 local checker에서 별도로 비교했다.
이 checker는 normalization fixture shape에 한정하며 전체 Session의 Analytics profile·Domain ID 규칙·실제 승인 gate를 구현/수용한 것이 아니다.

bridge probe는 정상 필드/terms 조합 1개와 component 2개/top hash 변경 3개가 true인 것,
adapter/digest/policy 필드 변경 4개와 terms 변경 1개가 false인 것을 확인했다.
hash 변경에서 true라는 관측은 승인 성공이 아니다. 함수가 그 hash identity 검증을 담당하지 않는다는 source 수준 증거다.
flat registry hash와 nested hash의 codec이 같다고 해석하거나 새 계산식을 정의하지 않았다.

JSON Schema/예시의 최소 재현(저장소 root, 검증 환경의 jsonschema 사용):

```powershell
python -c "import json; from pathlib import Path; from jsonschema import Draft202012Validator as V; p=Path('docs/design'); s=json.loads((p/'import-pin-manifest-v1.schema.json').read_text(encoding='utf-8')); V.check_schema(s); V(s).validate(json.loads((p/'import-pin-manifest-example.json').read_text(encoding='utf-8'))); print('envelope shape OK; not approval')"
```

원문/예산·source probe의 세부 local 검사 기록은 integration의 ignored 작업 산출물로 보관했다.
이 재현 명령은 위 전체 경계/bridge 검사를 실행하는 명령이 아니며 실제 provider 테스트로 표시하지 않는다.

## 남은 조건

IPR-A01/02의 파일/선택 규칙은 구체화/정적 비교했지만 실제 loader와 승인 처리 수용은 미완료다.
IPR-A03/04의 정본 component/composite projection/vector·stage별 pin/terms 적용·승인 artifact 전달/배포 digest 검증이 남아 있다.
IPR-A05~08의 실제 legacy DB inventory/decoder·원 replay/Tx/차단·runtime 수용도 별도다.
로컬에서는 새 Go 업무 코드/DB migration·Compute 실행·HTTP/consumer·E2E·메모리/성능·운영 인계를 실행하지 않았다.
기존 PR CI suite가 성공해도 새 승인 provider의 수용 증거로 해석하지 않는다.

다음은 Context의 nested component/composite hash projection과 독립 고정 vector 범위를 먼저 확정하는 작업이다.
기존 input/result/flat hash를 바꾸거나 실제 legacy/배포 승인 없이 provider를 활성화하지 않는다.
