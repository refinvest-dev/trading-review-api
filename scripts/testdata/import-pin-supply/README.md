# Import pin supply contract fixtures

**합성 정적 계약 예제다. 실제 승인 release/manifest·측정 실행물·실행된 support report가 아니다.**
[payload 계약](../../../docs/design/import-pin-supply-contract.md)과 [신뢰 경계](../../../docs/design/import-pin-release-verification.md)를 따른다.

| 파일 | 목적 |
|---|---|
| terms.json | synthetic instrument 한 개와 decimal 원문 `0.0100`·`0.100`·`1.00` |
| evidence.json | 원 pin/profile/policy·terms SHA·가짜 build/report digest를 결속 |
| manifest.json | default/policy binding·evidence SHA |
| release.json | manifest SHA와 전체 evidence/terms 참조 |
| expected.json | **테스트 입력**: 외부 expected release SHA/build/report를 흉내 내고 예상 wire/고정 composite hash를 저장 |

expected.json은 신뢰 설정/승인 catalog가 아니다. 그 값을 production allowlist/config로 복사하지 않는다.
실제 support report 원문은 없으며 report digest는 합성 문자열에서 계산했다. Schema가 맞는다는 이유로 report가 실행/승인됐다고 표시하지 않는다.
pin은 [Context 고정 ASCII oracle](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/fixtures/trading-import-pins/normalization-pin-hash-v1.json)의 inputVersionSet과 정확히 같다.
그 oracle의 semantic N/R digest는 서로 다르며 현재 Compute의 단일 supported digest에 대응하는 승인 profile이 아니다.
실제 catalog 전체 지원을 주장하는 instrument도 아니다. 기존 [shape-only 예시](../../../docs/design/import-pin-manifest-example.json)의 합성 hash는 바꾸지 않았다.

```powershell
python -m pip install -r scripts/requirements-import-pin-supply.txt
python -B scripts/verify-import-pin-supply.py
python -B scripts/test-import-pin-supply.py
```

저장소 root에서 실행한다. 첫 검사는 고정 원 bytes/Schema/세 pin hash/참조·terms/wire를 확인한다.
회귀 검사는 부정 입력마다 정확한 내부 거절 사유를 확인한다. `unittest` method는 9개이며 각 subtest는 별도 경계/변형을 검증한다.

- UTF-8/BOM/surrogate/중복 key/trailing JSON/NaN·Infinity/literal version·각 파일 byte/depth 한도.
- profile/default/policy·evidence 원 pin 문자열·release closure/ID 참조 불일치와 unknown field.
- terms 중복/누락·version 불일치·초기 scope·decimal 숫자/지수/음수/0·정수 표기.
- 외부 release anchor·측정 build·독립 report 불일치, 원 bytes LF/CRLF 변조·미참조/누락 artifact·2 MiB 초과.
- 16개 profile/공유 terms dedup와 non-default 누락, 128개 catalog/129개 거절, 동일 snapshotID의 다른 SHA·동일 instrument/version의 다른 descriptor 거절.
- component/composite hash·신규 Analytics/null/empty terms 거절, UTF-16 정렬·NFC/NFD 구분.

mutation helper는 **심층 부정 테스트에서만** manifest/evidence/release SHA를 다시 결속한다. runtime loader가 supplied expected SHA를 다시 만드는 동작의 예시가 아니다.
원문 해시가 고정되어 있으므로 이 디렉터리 `.gitattributes`에서 JSON은 `-text`로 관리한다. checkout의 LF/CRLF 변환으로 fixture bytes를 변경하지 않는다.
기대 hash를 CI에서 재작성하지 않는다. 원 payload를 의도적으로 바꾸면 참조와 독립 검토를 함께 갱신한다.
