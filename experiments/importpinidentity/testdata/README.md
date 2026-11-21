# Context pin oracle의 고정 테스트 snapshot

source: Context `61f29035bbb1547af0be4a6d98a1f99f600d4828`의
[normalization-pin-hash-v1.json](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/fixtures/trading-import-pins/normalization-pin-hash-v1.json).
source byte SHA-256은 `26cc664a6aad8def936d45df4caae9dc0431bbd4bde582927b4e91fb59069fac`, 크기는 83630 bytes다.
Git blob과 복사본 원 bytes의 exact 일치를 별도 검사하며 `.gitattributes`의 `-text`로 checkout 변환을 막는다.

6개 synthetic input의 18 projection/canonical JSON/UTF-8 hex/hash·동등 표현 3개·관계 3개·거절 24개를 그대로 소비한다.
fixture test가 원 bytes SHA와 규칙/개수를 확인하고 실제 Go 결과를 고정값과 비교한다. CI에서 예상값을 재생성하지 않는다.
source가 바뀌면 정본 변경/원 projection·bytes/hash diff를 먼저 검토하고 고정 source·파일·검증 기대를 함께 갱신한다.
실패를 없애기 위해 snapshot의 expected hash나 원 SHA만 임의 수정하지 않는다.

이 파일은 **신규 identity 실험에 한정한 snapshot**이다. Go 전체 OpenAPI/Context 문서 sync나 CONTEXT_REVISION 체계를 구축한 것이 아니다.
제품 정본 소유권은 Context에 있다. synthetic digest/terms는 actual catalog·지원 release·승인 근거가 아니다.
기존 normalization input/result/flat engine vector는 복사·재작성하지 않았다. [실험 범위](../README.md)를 따른다.
