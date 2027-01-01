package extract

import (
	"strings"
	"testing"
)

// Each case was once a wrong name or a range that ended too early or too late.
func TestRanges(t *testing.T) {
	type want struct {
		name     string
		from, to int
	}
	for _, c := range []struct {
		path, src string
		want      []want
		not       []string // names that are no definitions
	}{
		{"a.ts", "export function useThing<\n  T,\n>(a: T) {\n  return a\n}\n\n/** Next. */\nexport const map: Record<\n  string,\n  number\n> = {\n  a: 1,\n}\n",
			[]want{{"useThing", 1, 5}, {"map", 8, 13}}, nil},
		{"a.ts", "type Pick<T> = undefined extends T\n  ? 1\n  : 2\n\ntype Next = 1\nconst QUERY = `\n  a\n`\n",
			[]want{{"Pick", 1, 3}, {"Next", 5, 5}, {"QUERY", 6, 8}}, nil},
		{"a.ts", "export const enum Dir {\n  Up,\n}\n", []want{{"Dir", 1, 3}}, []string{"enum"}},
		{"order_controller.js", "export default class extends Controller {\n  connect() {\n    setTimeout(() => {\n    }, 1)\n  }\n}\n\ntest('x', () => {\n})\n",
			[]want{{"order_controller", 1, 6}, {"connect", 2, 5}}, []string{"extends", "setTimeout", "test"}},
		{"a.rs", "#[macro_export]\nmacro_rules! shop {\n    ($x:expr) => {\n        $x\n    };\n}\n\npub(crate) async unsafe fn load<'a, T: Into<Vec<u8>>>(x: &'a T) {\n}\n\nextern \"C\" fn call() {}\n",
			[]want{{"shop", 1, 6}, {"load", 8, 9}, {"call", 11, 11}}, nil},
		{"a.java", "@Deprecated @SuppressWarnings(\"x\")\npublic static final class Shop {\n    @Inject private Shop() {\n    }\n}\n", []want{{"Shop", 1, 5}}, []string{"Deprecated", "SuppressWarnings"}},
		{"prettier.ts", "export class Repo\n  extends Base<A, B>\n  implements Reader\n{\n  async find(shop: string): Promise<A[]> {\n    return this.query(shop)\n  }\n  async create(\n    shop: string,\n    items: Item[],\n  ): Promise<A> {\n    return this.save(shop, items)\n  }\n}\n\nfunction next()\n{\n  return 1\n}\n",
			[]want{{"Repo", 1, 14}, {"find", 5, 7}, {"create", 8, 13}, {"next", 16, 19}}, nil},
		{"a.ex", "defmodule Shop do\n  def delete(conn, _params) do\n    conn\n  rescue\n    e -> e\n  after\n    1\n  end\n\n  def new(conn), do: conn\nend\n", []want{{"delete", 2, 8}, {"new", 10, 10}}, nil},
		{"a.rb", "class Shop\n  def new\n    1\n  rescue Error => e\n    2\n  ensure\n    3\n  end\n\n  def lock(x)\n    x\n  end\nend\n", []want{{"Shop", 1, 13}, {"new", 2, 8}, {"lock", 10, 12}}, nil},
		{"new.rs", "impl<F: Fn(&str) -> bool> Filter<F> {\n    pub fn new(f: F) -> Self {\n        Self { f }\n    }\n}\n", []want{{"Filter", 1, 5}, {"new", 2, 4}}, []string{"bool"}},
		{"a.dart", "class Shop {\n  Shop(this.a);\n  factory Shop.fromJson(Map j) {\n    return Shop(j);\n  }\n  Future<void> delete(String key) async {\n    await box.delete(key);\n    list.forEach((x) {\n      print(x);\n    });\n  }\n}\n",
			[]want{{"Shop", 1, 12}, {"fromJson", 3, 5}, {"delete", 6, 11}}, []string{"forEach", "print"}},
		{"print.java", "class Shop {\n    public String print(Shop s) {\n        lock(s);\n        return new Shop() {\n        };\n    }\n\n    void lock(Shop s) {\n    }\n}\n", []want{{"print", 2, 6}, {"lock", 8, 9}}, []string{"new"}},
		{"b.cs", "class Shop : IShop\n{\n    public (int, string) Find(int id)\n    {\n        using (var x = Open())\n        {\n        }\n        return (1, null);\n    }\n\n    void IShop.Save(Order o)\n    {\n    }\n}\n", []want{{"Shop", 1, 14}, {"Find", 3, 9}, {"Save", 11, 13}}, []string{"public", "using"}},
		{"shop.h", "class SHOP_EXPORT Shop : public Base {\n public:\n  void run();\n};\n\nstruct [[nodiscard]] Item {\n  int a;\n};\n\nclass __declspec(dllexport) Cart final {\n};\n\nstruct Point point = {1, 2};\n",
			[]want{{"Shop", 1, 4}, {"Item", 6, 8}, {"Cart", 10, 11}}, []string{"SHOP_EXPORT", "__declspec", "point"}},
		{"shop_test.cc", "TEST(Coding, Fixed32) {\n  a();\n}\n\nTEST(Coding, Fixed64) {\n  b();\n}\n", []want{{"Fixed32", 1, 3}, {"Fixed64", 5, 7}}, []string{"TEST"}},
		{"branch.c", "int run(struct shop *s)\n{\n#ifdef SINGLE\n\tstep(s);\n#else\n\twhile (next(s)) {\n#endif\n\twork(s);\n#ifndef SINGLE\n\t}\n#endif\n\treturn 1;\n}\n\nint next(void)\n{\n\treturn 1;\n}\n", []want{{"run", 1, 13}, {"next", 15, 18}}, nil},
		{"meter.c", "int run(int x)\n{\n#ifdef TRACE\n#define STEP(n) do { \\\n\tputs(\"step\"); \\\n} while (0)\n#else\n#define STEP(n) do { \\\n\ttotal += n; \\\n} while (0)\n#endif\n\treturn 1;\n}\n\nint next(void)\n{\n\treturn 1;\n}\n", []want{{"run", 1, 13}, {"next", 15, 18}}, nil},
		{"strict.c", "int run(int a, int b)\n{\n#ifdef STRICT\n\tif (a) {\n\t\tif (b) {\n#else\n\tif (a || b) {\n#endif\n\t\twork(a, b);\n#ifdef STRICT\n\t\t}\n#endif\n\t}\n\treturn 1;\n}\n\nint next(void)\n{\n\treturn 1;\n}\n", []want{{"run", 1, 15}, {"next", 17, 20}}, nil},
		{"attr.c", "static void __attribute__((noreturn))\ndie(const char *fmt)\n{\n\texit(1);\n}\n\nstruct __attribute__((packed)) header {\n\tint size;\n};\n\n#if defined(__GNUC__) \\\n    && defined(__x86_64__)\n#define HAVE_CPUID 1\n#endif\n\nint cpu_count(void)\n{\n\treturn 1;\n}\n",
			[]want{{"die", 2, 5}, {"header", 7, 9}, {"HAVE_CPUID", 13, 13}, {"cpu_count", 16, 19}}, []string{"__attribute__", "defined"}},
		{"url.cc", "class URL final {\n  int port() const {\n    return port_;\n  }\n};\n\nstruct JSON final : public Value {\n  int size;\n};\n", []want{{"URL", 1, 5}, {"port", 2, 4}, {"JSON", 7, 9}}, []string{"final"}},
		{"raw.rs", "impl Flag for Glob {\n    fn doc(&self) -> &str {\n        r#\"\nBI \"g\" 'ab{c,d\nfn no() {\n\"#\n    }\n    fn path(&self) -> &str { r\"C:\\\" }\n    fn next(&self) {\n        a()\n    }\n}\n", []want{{"Glob", 1, 12}, {"doc", 2, 7}, {"path", 8, 8}, {"next", 9, 11}}, []string{"no"}},
		{"raw.cc", "const char* kText = R\"js(\nint no() {\n  \"a\n)js\";\n\nint next() {\n  return 1;\n}\n", []want{{"next", 6, 8}}, []string{"no"}},
		{"Raw.cs", "class Shop\n{\n    string Sql() {\n        return @\"SELECT \"\"a{\"\"\n            FROM b { \";\n    }\n\n    void Next() {\n        A();\n    }\n}\n", []want{{"Shop", 1, 11}, {"Sql", 3, 6}, {"Next", 8, 10}}, nil},
		{"over.swift", "class A {\n    func add(_ a: Int) {\n        b()\n    }\n\n    func add(_ a: String) {\n        b()\n    }\n}\n", []want{{"add", 2, 8}}, nil},
		{"a.py", "class NotFound(Exception):\n    \"\"\"Raised when\n\n    nothing is there.\n    \"\"\"\n\nQUERY = \"\"\"\nselect 1\n\"\"\"\n\ndef a():\n    pass\n",
			[]want{{"NotFound", 1, 5}, {"QUERY", 7, 9}, {"a", 11, 12}}, nil},
		{"a.kt", "fun <T : Comparable<T>> Flow<T>.asResult(): Flow<T> =\n    this\n\nfun interface Loader {\n    fun load()\n}\n\noperator fun invoke() = combine(\n    a,\n) { x, y ->\n    x\n}\n\nval sizes = listOf(\n    // small\n    1,\n)\n",
			[]want{{"asResult", 1, 2}, {"Loader", 4, 6}, {"invoke", 8, 12}, {"sizes", 14, 17}}, []string{"Flow", "interface"}},
		{"a.swift", "class A {\n    override class func setUp() {\n    }\n    class var shared: A { A() }\n}\n", []want{{"A", 1, 5}, {"setUp", 2, 3}}, []string{"func", "var"}},
		{"a.cs", "class A\n{\n    public string Name() =>\n        name;\n}\n", []want{{"A", 1, 5}, {"Name", 3, 4}}, nil},
		{"a.cc", "Shop::Shop(int n) : open_(true), count_{n} {\n  run();\n}\n\nint next() {\n  return 1;\n}\n", []want{{"Shop", 1, 3}, {"next", 5, 7}}, nil},
		{"a.c", "int a(int x)\n{\n#ifdef FAST\n  if (x) {\n#else\n  if (!x) {\n#endif\n  }\n  return x;\n}\n\nint b(void) {\n  return 1;\n}\n\ndouble\nc\n (int x)\n{\n  return x;\n}\n",
			[]want{{"a", 1, 10}, {"b", 12, 14}, {"c", 17, 21}}, nil},
		{"App.tsx", "export class App extends Base<Props> {\n  state = { a: 1 };\n  private onDrop = async (\n    e: DragEvent,\n  ): Promise<void> => {\n    await load(e);\n  };\n  public size: Size = (a + b) / 2;\n  toggle = withUpdates(() => {\n    run();\n  });\n  override render() {\n    return this.size;\n  }\n  static create<T extends Map<string, T>>(\n    a: T,\n  ) {\n    return a;\n  }\n  private static *steps<\n    T,\n  >(a: T) {\n    yield a;\n  }\n}\n",
			[]want{{"App", 1, 25}, {"onDrop", 3, 7}, {"render", 12, 14}, {"create", 15, 19}, {"steps", 20, 24}}, []string{"state", "size", "override", "static"}},
		{"response.js", "res.status = function status(code) {\n  return this;\n};\n\nres.set =\nres.header = function header(a) {\n  return a;\n};\n\nexports.etag = create({ weak: false });\nexports.load = async (a) => {\n  run(a);\n};\n\ndefineGetter(req, 'protocol', function protocol() {\n  return 1;\n});\n",
			[]want{{"status", 1, 3}, {"set", 5, 8}, {"header", 6, 8}, {"load", 11, 13}, {"protocol", 15, 17}}, []string{"etag"}},
		{"build.mjs", "export default async function (a) {\n  return a;\n}\n", []want{{"build", 1, 3}}, nil},
		{"List.tsx", "const List = () => {\n  const half = (a + b) / 2;\n  let found\n  const pick = (a: A): B => {\n    return a;\n  };\n  const body = (\n    <p>{half}</p>\n  );\n  return body;\n};\n\nexport default React.memo(List, (a, b) => a === b);\n",
			[]want{{"List", 1, 11}, {"pick", 4, 6}}, []string{"half", "found", "body"}},
		{"shims.d.ts", "declare module 'pica' {\n  interface Options {\n    a: 1\n  }\n  export type Size = number\n}\n\ndeclare global {\n\tnamespace App {\n\t\tinterface Platform {\n\t\t\tb: 1\n\t\t}\n\t}\n}\n",
			[]want{{"Options", 2, 4}, {"Size", 5, 5}, {"App", 9, 13}, {"Platform", 10, 12}}, []string{"pica"}},
		{"Cart.svelte", "<script lang=\"ts\">\n\ttype Item = { id: string };\n\n\texport let items: Item[] = [];\n\tconst MAX_ITEMS = 5;\n\tfunction add(a: Item) {\n\t\tconst next = 1;\n\t}\n</script>\n\n<p>{items.length}</p>\n",
			[]want{{"Item", 2, 2}, {"items", 4, 4}, {"MAX_ITEMS", 5, 5}, {"add", 6, 8}}, []string{"next"}},
		{"head.ts", "export const isInput = (\n  a: A | null,\n): a is\n  | B\n  | C => {\n  return true;\n};\n\ninterface Out<\n  T,\n>\n  // only once\n  extends Base<T> {\n  a: 1;\n}\n\nconst nameRE =\n  /^a$/\n\nfunction text(a: A) {\n  const b = `\n${a.map((x) => x)}\n`;\n\n  return b;\n}\n",
			[]want{{"isInput", 1, 7}, {"Out", 9, 15}, {"nameRE", 17, 18}, {"text", 20, 26}}, nil},
		{"Setup.cs", "[assembly: Order(Off = true)]\n\nnamespace Shop\n{\n    public class Cart\n    {\n        public object Load(int id)\n        {\n            return id;\n        }\n\n        [Route(\n            \"/cart\",\n            Name = \"cart\")]\n        public async Task<(string name, int count)> Find(int id)\n        {\n            return (null, 1);\n        }\n\n        void Model.ILoader<Cart, int>.Save(Cart c)\n        {\n        }\n    }\n}\n",
			[]want{{"Cart", 5, 23}, {"Load", 7, 10}, {"Find", 12, 18}, {"Save", 20, 22}}, []string{"Order", "Route"}},
		{"Props.cs", "public class Cart\n{\n    private const int MaxOpen = 5;\n    private static readonly Dictionary<string, int> Sizes = new()\n    {\n        [\"a\"] = 1,\n    };\n    public int Id { get; set; }\n    public bool Empty => Count(1) == 0;\n    public int Total\n    {\n        get { return 1; }\n    }\n}\n",
			[]want{{"Cart", 1, 14}, {"MaxOpen", 3, 3}, {"Sizes", 4, 7}, {"Empty", 9, 9}, {"Total", 10, 13}}, []string{"Id"}},
		{"Types.java", "class Types {\n  public static final Adapter<Bits> BIT_SET =\n      new Adapter<Bits>() {\n        public Bits read(Reader in) {\n          return null;\n        }\n      };\n  private static final int limit = 5;\n  private static final int late;\n  public <T> @Nullable Adapter<T> create(Shop shop) {\n    return null;\n  }\n\n  @Tag(\n      name = \"x\")\n  public @interface Since {\n    double value();\n  }\n}\n",
			[]want{{"Types", 1, 19}, {"BIT_SET", 2, 7}, {"read", 4, 6}, {"limit", 8, 8}, {"late", 9, 9}, {"create", 10, 12}, {"Since", 14, 18}}, nil},
		{"shop.hh", "LIB_WARNINGS_PUSH_(4251)\n\nnamespace shop {\n\nclass Cart {\n public:\n  Cart(int n) : n_(n) {\n  }\n  ~Cart() {\n  }\n\n private:\n  int n_;\n};\n\ntemplate <typename T,\n          LIB_IF(is_cart<T>::value)>\nstruct size_of<T, void> : base<T> {\n};\n\ntemplate <typename K, class C>\ninline bool List<K, C>::Iterator::Valid() const {\n  return true;\n}\n\nclass Cart::Builder {\n};\n\nextern \"C\" int shop_open(int id) {\n  return id;\n}\n\n}\n",
			[]want{{"Cart", 5, 14}, {"~Cart", 9, 10}, {"size_of", 16, 19}, {"Valid", 21, 24}, {"Builder", 26, 27}, {"shop_open", 29, 31}}, []string{"LIB_WARNINGS_PUSH_", "LIB_IF"}},
		{"order.h", "LIB_BEGIN_SHOP\nclass Order {\n  Order(int n) : id(n), open(true) {\n  }\n  explicit operator bool() const { return open; }\n  operator lib::text() const { return 0; }\n  bool operator==(const Order& o) const {\n    return id == o.id;\n  }\n  const int id;\n};\n\nvoid Shop::Less::operator()(int a) {\n}\n\n#define NO_COPY(type) \\\n  void operator=(type const &) = delete\n\nenum Kind {\n  ORDER_NEW = 1,\n  ORDER_OLD\n};\nLIB_END_SHOP\n\nint last() {\n}\n",
			[]want{{"Order", 2, 11}, {"operator bool", 5, 5}, {"operator text", 6, 6}, {"operator==", 7, 9}, {"operator()", 13, 14}, {"NO_COPY", 16, 17}, {"Kind", 19, 22}, {"ORDER_NEW", 20, 20}, {"ORDER_OLD", 21, 21}, {"last", 25, 26}}, []string{"LIB_BEGIN_SHOP", "LIB_END_SHOP", "bool", "text", "operator", "operator=", "id", "open"}},
		{"shop.h", "typedef struct {\n  int id;\n} shop;\n\n#define shop_id(s) ((s).id)\n#define SHOP_EACH(s, x) \\\n  for (x = 0; x < 3; x++) \\\n    visit(s, x)\n\nstatic const char *const kNames[] = {\n  \"a\",\n};\n",
			[]want{{"shop", 1, 3}, {"shop_id", 5, 5}, {"SHOP_EACH", 6, 8}, {"kNames", 10, 12}}, nil},
		{"a.dart", "void check<B extends Base<S>, S>(\n  S Function()? seed,\n) {\n  run();\n}\n", []want{{"check", 1, 5}}, []string{"Function"}},
		{"const.rb", "module Shop\n  VERSION = \"1\"\n  Missing = Class.new(Error)\n  SIZES = [\n    1,\n  ].freeze\n\n  class Cart\n    HELP = <<~TEXT\n      class No\n    TEXT\n\n    SQL = <<-'X' + <<Y\n  a = 'b\n      X\nNO = 1\nY\n    LAST = 1\n  end\nend\n",
			[]want{{"Shop", 1, 20}, {"VERSION", 2, 2}, {"Missing", 3, 3}, {"SIZES", 4, 6}, {"Cart", 8, 19}, {"HELP", 9, 11}, {"SQL", 13, 17}, {"LAST", 18, 18}}, []string{"No", "NO"}},
		{"heredoc.rb", "class Shop\n  def help\n    warn <<EOF\nThe shop is closed.\nEOF\n    exit 1\n  end\n\n  def add(x)\n    @items << x\n  end\n\nprivate\n\n  def <=>(other)\n    0\n  end\n\n  def self.[](id)\n    id\n  end\n\n  def size = 1\n\n  private\n\n  def last\n  end\nend\n",
			[]want{{"Shop", 1, 29}, {"help", 2, 7}, {"add", 9, 11}, {"<=>", 15, 17}, {"[]", 19, 21}, {"size", 23, 23}, {"last", 27, 28}}, nil},
		{"branches.py", "def first():\n    pass\n\nif FAST:\n    LIMIT = 5\n\n    def load():\n        pass\n\n    class Shop:\n        _STATES = (\n            1,\n        )\n\n        def öffnen(self):\n            class Local:\n                NO = 1\n",
			[]want{{"first", 1, 2}, {"LIMIT", 5, 5}, {"load", 7, 8}, {"Shop", 10, 17}, {"_STATES", 11, 13}, {"öffnen", 15, 17}}, []string{"NO"}},
		{"values.py", "__all__ = [\n    \"app\",\n]\napp = Shop(\n    name=1,\n)\ntype Ids = list[int]\nlimit: int = 5\n\nclass Cart:\n    size = 1\n    COLORS = [\n        1,\n    ]\n\nif app.ready: run(a=1)\nelse: app = None\nfor x in app:\n    row = x\napp.size = 1\n",
			[]want{{"app", 4, 6}, {"Ids", 7, 7}, {"limit", 8, 8}, {"Cart", 10, 14}, {"COLORS", 12, 14}}, []string{"__all__", "size", "else", "row", "if", "name"}},
		{"text.py", "class Shop:\n    def show(self):\n        text = \"\"\"\n+---+\n\"\"\".strip()\n        return text\n\n    def broken(self):\n        run(\n\n    def next(self):\n        pass\n",
			[]want{{"Shop", 1, 12}, {"show", 2, 6}, {"next", 11, 12}}, nil},
		{"edit.go", "package a\n\nfunc first() {\n\tif x {\n\t\ty()\n}\n\n// Shop sells.\ntype Shop struct {\n\tid int\n}\n\nfunc (s *Shop) Open(\n\tid int,\n) error {\n\treturn nil\n}\n\nfunc last() {}\n\nvar limit = 1\n" + strings.Repeat("\nfunc f() {\n\ta(\n}\n", 12),
			[]want{{"first", 3, 6}, {"Shop", 9, 11}, {"Open", 13, 17}, {"last", 19, 19}, {"limit", 21, 21}}, nil},
		{"merge.rb", "class Shop\n  def a\n<<<<<<< HEAD\n    1\n=======\n    2\n>>>>>>> topic\n  end\n\n  def b\n  end\nend\n", []want{{"Shop", 1, 12}, {"a", 2, 8}, {"b", 10, 11}}, nil},
		{"merge.go", "package a\n\nfunc a() {\n<<<<<<< HEAD\r\n\tb()\n=======\r\n\tc()\n>>>>>>> topic\n}\n\nfunc d() {\n}\n", []want{{"a", 3, 9}, {"d", 11, 12}}, nil},
		{"own.dart", "typedef Pick<T> = void Function(T);\n\nfinal shopProvider = Provider<Shop>((ref) {\n  return Shop();\n});\n\nclass _$Shop$hu extends Shop {\n  _$Shop$hu(this.a)\n    : b = a,\n      super(1);\n\n  Cart({int? a}) : _a = a ?? 1 {\n    run();\n  }\n\n  @override\n  // same id\n  bool operator ==(Object other) =>\n      identical(this, other) ||\n      other is Shop;\n\n  Map<String, int> get items {\n    return {};\n  }\n\n  _$Res call(int a) {\n    return a;\n  }\n}\n\nextension on Basket {\n}\n",
			[]want{{"Pick", 1, 1}, {"shopProvider", 3, 5}, {"_$Shop$hu", 7, 29}, {"==", 16, 20}, {"items", 22, 24}, {"call", 26, 28}, {"Cart", 12, 14}, {"Basket", 31, 32}}, []string{"identical", "on", "_"}},
		{"own.kt", "internal actual class Shop\ninternal constructor(val id: Int) :\n    Base() {\n    actual override fun size(): Int = 1\n\n    val open: Boolean\n        get() = true\n\n    @Query(\n        value = \"a\",\n    )\n    fun load(\n        a: Int,\n    ): List<Int> =\n        listOf(a)\n\n    fun flow() = make {\n    }\n        .distinct()\n\n    fun `is open`() {\n    }\n}\n\nexpect val limit: Int\n\nprivate val SHOP_IDS = listOf(\n    1,\n)\n",
			[]want{{"Shop", 1, 23}, {"size", 4, 4}, {"open", 6, 7}, {"load", 9, 15}, {"flow", 17, 19}, {"is open", 21, 22}, {"limit", 25, 25}, {"SHOP_IDS", 27, 29}}, nil},
		{"own.swift", "package struct Shop {\n    var name: String { \"a\" }\n    var size = 1\n    @State private var total: Int {\n        1\n    }\n    var seen: Int {\n        didSet {}\n    }\n    public init?(_ a: Int) {\n        b(#\"{\"a\\\"#)\n    }\n\n    static func == (a: Shop, b: Shop) -> Bool {\n        true\n    }\n\n    func load(_ a: Int) async throws\n        -> Int {\n        1\n    }\n\n    @Test(\"x\", arguments: [\n        1,\n    ])\n    func `default`() {\n    }\n}\n\npublic macro GET() =\n    #externalMacro(module: \"a\")\n",
			[]want{{"Shop", 1, 28}, {"total", 4, 6}, {"init", 10, 12}, {"==", 14, 16}, {"load", 18, 21}, {"default", 23, 27}, {"GET", 30, 31}}, []string{"name", "seen"}},
		{"own.rs", "pub const EXT: &str = \"rs\";\nstatic TABLE: &[u8] = &[\n    1,\n];\nconst HELP: &str = \"\\\nfn no() {\n\";\n\nfn next() {\n}\n", []want{{"EXT", 1, 1}, {"TABLE", 2, 4}, {"HELP", 5, 7}, {"next", 9, 10}}, []string{"no"}},
		{"own.scala", "private[shop] object Shop:\n  def size(\n      a: Int\n  ): Int =\n    a\n\nclass Cart private[shop] (val a: Int)\n    extends Base\n    with Item {\n  def b = 1\n}\n", []want{{"Shop", 1, 5}, {"size", 2, 5}, {"Cart", 7, 11}}, nil},
		{"own.ex", "defmodule Shop do\n  defdelegate get(id), to: Store\n\n  defmacrop is_open(a) do\n    a\n  end\n\n  def run(a) do\n    attach(\n      fn event, _ -> event end\n    )\n  end\n\n  defimpl Encoder, for: Cart do\n  end\nend\n", []want{{"get", 2, 2}, {"is_open", 4, 6}, {"run", 8, 12}, {"Encoder", 14, 15}}, []string{"event"}},
		{"own.lua", "local M = {}\n\nM.open = function(a)\n  return a\nend\n\nlocal func = function()\n  return 1\nend\n", []want{{"open", 3, 5}, {"func", 7, 9}}, []string{"="}},
		{"own.sh", "#!/bin/sh\nload() {\n  awk '\n    { print \"{\" }\n  '\n  cat <<EOF\n}\nEOF\n}\n\nnext() { a; }\n", []want{{"load", 2, 9}, {"next", 11, 11}}, nil},
	} {
		f := Parse(c.path, c.src)
		for _, w := range c.want {
			sym(t, f, w.name, w.from, w.to)
		}
		for _, y := range f.Syms {
			for _, n := range c.not {
				if y.Name == n {
					t.Errorf("%s: %q is listed as a definition", c.path, n)
				}
			}
		}
	}
}

func TestTestPaths(t *testing.T) {
	for _, p := range []string{"tests/a.php", "Tests/Unit/A.php", "src/Shop.Tests/A.cs", "src/a.spec.ts", "a_test.go", "test_a.py", "app/models/user_spec.rb", "OrderTests.swift", "spec/a.rb", "app/src/testDemo/kotlin/A.kt", "app/src/androidTest/java/A.java"} {
		if !IsTest(p) {
			t.Errorf("%s is a test", p)
		}
	}
	for _, p := range []string{"lib/shop/api_spec.ex", "app/Latest.php", "src/contest.ts", "src/abTest/variant.ts", "docs/testing.md", "src/Attestation.java"} {
		if IsTest(p) {
			t.Errorf("%s is no test", p)
		}
	}
}
