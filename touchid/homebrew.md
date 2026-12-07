# Homebrew

From the first release whose macOS archives contain `ocluso-touch-id`, the formula in
`deeajayi/homebrew-tap` needs one more line. The helper must not be on PATH, and ocluso
looks for it in `libexec` next to its own `bin`:

```ruby
  def install
    bin.install "ocluso"
    libexec.install "ocluso-touch-id" if OS.mac?
  end
```
